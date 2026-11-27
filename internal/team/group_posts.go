package team

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	ErrGroupPost     = errors.New("group message must contain 1–32768 bytes and valid member mentions")
	ErrDeliveryStale = errors.New("group delivery no longer matches current authority or configuration")
	ErrContextBusy   = errors.New("context has an unresolved run")
)

type GroupPost struct {
	Kind                         string
	AuthorName                   string
	Goal                         string
	Team, ID, Group, Actor, Text string
	Sequence, Revision           int64
	Deliveries                   []GroupDelivery
}

// GroupMention is a recipient explicitly selected in the composer. An empty
// Bot with Name "all" selects the current group; typed mentions stay in text.
type GroupMention struct {
	Bot, Name string
}

type GroupDelivery struct {
	Team, ID, Post, Context, Bot, Name, State, Run, Outcome, Reason string
	Messages                                                        []MessageRef
}

// GroupUnresolvedRuns finds attention-worthy contexts independently of the
// message page size. It exposes only identities and run state, not transcripts.
func (s *Store) GroupUnresolvedRuns(ctx context.Context, teamID, actor, groupID string) ([]GroupDelivery, error) {
	var result []GroupDelivery
	err := s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, teamID, actor, groupID, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT c.id,c.bot_id,b.name,r.id,r.state
 FROM runs r JOIN contexts c ON c.team_id=r.team_id AND c.id=r.context_id
 JOIN bots b ON b.team_id=c.team_id AND b.id=c.bot_id
 JOIN conversations v ON v.team_id=c.team_id AND v.id=c.conversation_id
 WHERE c.team_id=? AND c.conversation_id=? AND v.kind='group' AND r.state IN ('interrupted','needs_attention')
 ORDER BY c.bot_id,c.id,r.id`, teamID, groupID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d := GroupDelivery{Team: teamID, State: "accepted"}
			if err := rows.Scan(&d.Context, &d.Bot, &d.Name, &d.Run, &d.Outcome); err != nil {
				return err
			}
			result = append(result, d)
		}
		return rows.Err()
	})
	return result, err
}

// Match the DS-Bot literal/address/path boundaries. Names containing spaces use
// longest-match-first; offsets stay in the original UTF-8 text.
var mentionLiteral = regexp.MustCompile("(?s)```.*?(?:```|$)|`[^`\\n]*`|\\[[^\\]\\n]*\\]\\([^)]*\\)")
var allMentions = []string{"all", "everyone", "所有人", "全体"}

func asciiWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}
func mentionContinues(s string) bool {
	return s != "" && (asciiWord(s[0]) || strings.ContainsRune("-/\\", rune(s[0])) || s[0] == '.' && len(s) > 1 && (asciiWord(s[1]) || s[1] == '-'))
}

func groupTargets(text string, bots []Bot, admin string) ([]Bot, error) {
	return groupTargetsWithMode(text, bots, admin, "admin", nil)
}

func groupTargetsWithMode(text string, bots []Bot, admin, mode string, memberOrder []string, mentions ...GroupMention) ([]Bot, error) {
	sorted := slices.Clone(bots)
	slices.SortStableFunc(sorted, func(a, b Bot) int { return len(b.Name) - len(a.Name) })
	spans := mentionLiteral.FindAllStringIndex(text, -1)
	seen := map[string]bool{}
	var targets []Bot
	add := func(b Bot) {
		if !seen[b.ID] {
			seen[b.ID] = true
			targets = append(targets, b)
		}
	}
	// Resolve chips against this transaction's membership, not the rendered
	// body. A rename, a reused name, or a longer name formed by the next
	// word of the message must never silently redirect a selected Bot.
	for _, mention := range mentions {
		if mention.Bot == "" && mention.Name == "all" {
			for _, b := range sorted {
				add(b)
			}
			continue
		}
		i := slices.IndexFunc(sorted, func(b Bot) bool { return b.ID == mention.Bot && b.Name == mention.Name })
		if i < 0 {
			return nil, ErrGroupPost
		}
		add(sorted[i])
	}
	for at := 0; at < len(text); at++ {
		if text[at] != '@' || at > 0 && (asciiWord(text[at-1]) || strings.ContainsRune("./", rune(text[at-1]))) {
			continue
		}
		literal := false
		for _, span := range spans {
			if span[0] <= at && at < span[1] {
				literal = true
				at = span[1] - 1
				break
			}
		}
		if literal {
			continue
		}
		rest, matched := text[at+1:], 0
		for _, b := range sorted {
			if len(rest) >= len(b.Name) && strings.EqualFold(rest[:len(b.Name)], b.Name) && !mentionContinues(rest[len(b.Name):]) {
				add(b)
				matched = len(b.Name)
				break
			}
		}
		if matched == 0 {
			for _, alias := range allMentions {
				if len(rest) >= len(alias) && strings.EqualFold(rest[:len(alias)], alias) && !mentionContinues(rest[len(alias):]) {
					for _, b := range sorted {
						add(b)
					}
					matched = len(alias)
					break
				}
			}
		}
		if matched > 0 {
			at += matched
			continue
		}
		// A path is literal. An unrecognized standalone mention must not
		// silently dispatch to Admin after a typo or membership change.
		token := strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(" \t\r\n,，。!！?？;；", r) })
		if len(token) == 0 || !strings.ContainsAny(token[0], "/\\") {
			return nil, ErrGroupPost
		}
	}
	if len(targets) == 0 {
		if mode == "everyone" {
			if len(memberOrder) > 0 {
				byID := make(map[string]Bot, len(bots))
				for _, b := range bots {
					byID[b.ID] = b
				}
				for _, id := range memberOrder {
					if b, ok := byID[id]; ok {
						add(b)
					}
				}
			} else {
				for _, b := range bots {
					add(b)
				}
			}
		} else {
			for _, b := range bots {
				if b.ID == admin {
					add(b)
					break
				}
			}
		}
	}
	if len(targets) == 0 {
		return nil, ErrGroupPost
	}
	return targets, nil
}

// PostGroup commits the user message, its target snapshot and all independent
// context bindings together. ID is the caller's stable retry key.
func (s *Store) PostGroup(ctx context.Context, team, actor, group, id, text string, mentions ...GroupMention) (GroupPost, error) {
	var result GroupPost
	body := text
	if len(mentions) > 0 {
		parts := make([]string, 0, len(mentions)+1)
		for _, mention := range mentions {
			parts = append(parts, "@"+mention.Name)
		}
		if text != "" {
			parts = append(parts, text)
		}
		body = strings.Join(parts, " ")
	}
	if !scopeID.MatchString(id) || strings.TrimSpace(body) == "" || len(body) > 32768 {
		return result, ErrGroupPost
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, true); err != nil {
			return err
		}
		var oldGroup, oldActor, oldText string
		err := tx.QueryRowContext(ctx, "SELECT group_id,actor,body FROM group_posts WHERE team_id=? AND id=?", team, id).Scan(&oldGroup, &oldActor, &oldText)
		if err == nil {
			if oldGroup != group || oldActor != actor || oldText != body {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		g, err := loadGroup(ctx, tx, team, group)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT b.id,b.name FROM bots b JOIN group_members m ON m.team_id=b.team_id AND m.bot_id=b.id WHERE m.team_id=? AND m.group_id=? ORDER BY b.id`, team, group)
		if err != nil {
			return err
		}
		var bots []Bot
		for rows.Next() {
			var b Bot
			if err := rows.Scan(&b.ID, &b.Name); err != nil {
				rows.Close()
				return err
			}
			bots = append(bots, b)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		targets, err := groupTargetsWithMode(text, bots, g.Admin, g.Mode, g.Members, mentions...)
		if err != nil {
			return err
		}
		if err := queueGroupPost(ctx, tx, g, actor, id, body, "user", targets); err != nil {
			return err
		}
		return audit(ctx, tx, team, actor, "post_group", group, id)
	})
	if err == nil {
		posts, readErr := s.GroupPosts(ctx, team, actor, group, 0)
		err = readErr
		for _, p := range posts {
			if p.ID == id {
				result = p
				break
			}
		}
	}
	return result, err
}

// PostGroupFromBot records a group message authored by Main or an active group
// member Bot, filtering the sender out of delivery targets so a Bot never wakes
// itself up in a self-reply loop.
func (s *Store) PostGroupFromBot(ctx context.Context, team, callerBot, group, id, text string) (GroupPost, error) {
	return s.postGroupFromRun(ctx, team, callerBot, group, id, text, "")
}

func (s *Store) postGroupFromRun(ctx context.Context, team, callerBot, group, id, text, source string) (GroupPost, error) {
	var result GroupPost
	if !scopeID.MatchString(id) || strings.TrimSpace(text) == "" || len(text) > 32768 {
		return result, ErrGroupPost
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, callerBot, group, false); err != nil {
			return err
		}
		g, err := loadGroup(ctx, tx, team, group)
		if err != nil {
			return err
		}
		var callerName string
		if err := tx.QueryRowContext(ctx, "SELECT name FROM bots WHERE team_id=? AND id=?", team, callerBot).Scan(&callerName); err != nil {
			return err
		}
		body := text
		if callerBot != g.Admin {
			main, err := isMain(ctx, tx, team, callerBot)
			if err != nil {
				return err
			}
			if !main {
				body = fmt.Sprintf("[%s] %s", callerName, text)
			}
		}
		// Delivery outbox requires Main or group Admin authority on group_posts.actor.
		postActor := callerBot
		if callerBot != g.Admin {
			if main, err := isMain(ctx, tx, team, callerBot); err != nil {
				return err
			} else if !main {
				postActor = g.Admin
			}
		}
		var oldGroup, oldActor, oldText string
		qErr := tx.QueryRowContext(ctx, "SELECT group_id,actor,body FROM group_posts WHERE team_id=? AND id=?", team, id).Scan(&oldGroup, &oldActor, &oldText)
		if qErr == nil {
			if oldGroup != group || oldActor != postActor || oldText != body {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return qErr
		}
		rows, err := tx.QueryContext(ctx, `SELECT b.id,b.name FROM bots b JOIN group_members m ON m.team_id=b.team_id AND m.bot_id=b.id WHERE m.team_id=? AND m.group_id=? ORDER BY b.id`, team, group)
		if err != nil {
			return err
		}
		var bots []Bot
		for rows.Next() {
			var b Bot
			if err := rows.Scan(&b.ID, &b.Name); err != nil {
				rows.Close()
				return err
			}
			bots = append(bots, b)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		targets, err := groupTargetsWithMode(text, bots, g.Admin, g.Mode, g.Members)
		if err != nil {
			return err
		}
		targets = slices.DeleteFunc(targets, func(b Bot) bool { return b.ID == callerBot })
		if err := recordGroupWakes(ctx, tx, g, id, source, targets); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO group_posts(team_id,id,group_id,actor,body,group_revision,kind,author_name) VALUES (?,?,?,?,?,?,?,?)", g.Team, id, g.ID, postActor, body, g.deliveryRevision, "user", callerName); err != nil {
			return err
		}
		for _, b := range targets {
			if err := ensureGroupContextIdentity(ctx, tx, g.Team, postActor, g.ID, b.ID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO group_deliveries(team_id,id,post_id,context_id,bot_name) VALUES (?,?,?,?,?)", g.Team, groupDeliveryID(g.Team, id, b.ID), id, groupContextID(g.Team, g.ID, b.ID), b.Name); err != nil {
				return err
			}
		}
		return audit(ctx, tx, team, callerBot, "post_group_bot", group, id)
	})
	if err == nil {
		posts, readErr := s.GroupPosts(ctx, team, callerBot, group, 0)
		err = readErr
		for _, p := range posts {
			if p.ID == id {
				result = p
				break
			}
		}
	}
	return result, err
}

// GroupPosts exposes group messages/status to members. SDK transcript references
// remain scoped to their Context, and never authorize reading another transcript.
// limit=0 is the complete durable log; UI uses a bounded tail.
func (s *Store) GroupPosts(ctx context.Context, team, actor, group string, limit int) ([]GroupPost, error) {
	posts, _, err := s.GroupPostsPage(ctx, team, actor, group, GroupPostQuery{Limit: limit})
	return posts, err
}

// GroupPostQuery selects a window of a group's log by its durable sequence.
// Before>0 reads up to Limit posts strictly older than Before (paging back).
// Since>0 reads every post at or after Since (refreshing an already widened
// window, so new posts never push loaded ones out). Otherwise it reads the
// newest Limit posts; Limit<=0 means the complete log.
type GroupPostQuery struct {
	Before, Since int64
	Limit         int
}

// GroupPostsPage returns posts in ascending sequence order and whether any
// older post exists before the first one returned.
func (s *Store) GroupPostsPage(ctx context.Context, team, actor, group string, q GroupPostQuery) ([]GroupPost, bool, error) {
	var posts []GroupPost
	hasOlder := false
	err := s.readSnapshot(ctx, func(tx *sql.Tx) error {
		if err := groupAuthority(ctx, tx, team, actor, group, false); err != nil {
			return err
		}
		limit := q.Limit
		if limit <= 0 || q.Since > 0 {
			limit = -1
		}
		where, args := "", []any{team, group}
		switch {
		case q.Before > 0:
			where, args = " AND p.sequence<?", append(args, q.Before)
		case q.Since > 0:
			where, args = " AND p.sequence>=?", append(args, q.Since)
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.actor,p.body,p.sequence,p.group_revision,p.kind,p.author_name,coalesce(g.goal_id,'') FROM group_posts p LEFT JOIN goal_posts g ON g.team_id=p.team_id AND g.post_id=p.id WHERE p.team_id=? AND p.group_id=?`+where+` ORDER BY p.sequence DESC LIMIT ?`, append(args, limit)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			p := GroupPost{Team: team, Group: group}
			if err := rows.Scan(&p.ID, &p.Actor, &p.Text, &p.Sequence, &p.Revision, &p.Kind, &p.AuthorName, &p.Goal); err != nil {
				rows.Close()
				return err
			}
			posts = append(posts, p)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		slices.Reverse(posts)
		if len(posts) > 0 {
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM group_posts WHERE team_id=? AND group_id=? AND sequence<?)", team, group, posts[0].Sequence).Scan(&hasOlder); err != nil {
				return err
			}
		}
		for i := range posts {
			rows, err := tx.QueryContext(ctx, `SELECT d.id,d.context_id,c.bot_id,d.bot_name,d.state,coalesce(d.run_id,''),coalesce(r.state,''),d.reason FROM group_deliveries d JOIN contexts c ON c.team_id=d.team_id AND c.id=d.context_id LEFT JOIN runs r ON r.team_id=d.team_id AND r.id=d.run_id WHERE d.team_id=? AND d.post_id=? ORDER BY d.rowid`, team, posts[i].ID)
			if err != nil {
				return err
			}
			for rows.Next() {
				d := GroupDelivery{Team: team, Post: posts[i].ID}
				if err := rows.Scan(&d.ID, &d.Context, &d.Bot, &d.Name, &d.State, &d.Run, &d.Outcome, &d.Reason); err != nil {
					rows.Close()
					return err
				}
				posts[i].Deliveries = append(posts[i].Deliveries, d)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
			for j := range posts[i].Deliveries {
				d := &posts[i].Deliveries[j]
				refs, err := tx.QueryContext(ctx, "SELECT message_id,role,sdk_entry_id FROM message_ledger WHERE team_id=? AND context_id=? AND run_id=? ORDER BY message_id", team, d.Context, d.Run)
				if err != nil {
					return err
				}
				for refs.Next() {
					var ref MessageRef
					if err := refs.Scan(&ref.ID, &ref.Role, &ref.SDKEntry); err != nil {
						refs.Close()
						return err
					}
					d.Messages = append(d.Messages, ref)
				}
				err = refs.Err()
				refs.Close()
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
	return posts, hasOlder, err
}

// Only the outbox consumer can attach its manifest to a newly accepted Run.
// This transaction is the consumption boundary: accepted never becomes pending.
func acceptGroupDelivery(ctx context.Context, tx *sql.Tx, req RunRequest, payload string) error {
	if err := authorizeGoalDelivery(ctx, tx, req.Team, req.delivery); err != nil {
		return err
	}
	var actor, body, contextID, state, group string
	var revision, current int64
	err := tx.QueryRowContext(ctx, `SELECT p.actor,p.body,d.context_id,d.state,p.group_revision,g.delivery_revision,p.group_id FROM group_deliveries d JOIN group_posts p ON p.team_id=d.team_id AND p.id=d.post_id JOIN groups g ON g.team_id=p.team_id AND g.id=p.group_id WHERE d.team_id=? AND d.id=?`, req.Team, req.delivery).Scan(&actor, &body, &contextID, &state, &revision, &current, &group)
	if err != nil {
		return err
	}
	handoff, err := authorizeHandoffDelivery(ctx, tx, req.Team, req.Actor, req.Context, req.delivery, false)
	if err != nil {
		return err
	}
	if !handoff {
		if err := groupAuthority(ctx, tx, req.Team, actor, group, true); err != nil {
			return err
		}
	}
	expected, _ := json.Marshal(Prompt{Text: body})
	canonical, _, _ := canonicalPayload(expected)
	if req.ID != req.delivery || req.Request != req.delivery || req.Actor != actor || req.Context != contextID || req.ResumeOf != "" || payload != canonical {
		return ErrConflict
	}
	if state != "pending" || revision != current {
		return ErrDeliveryStale
	}
	_, err = tx.ExecContext(ctx, "UPDATE group_deliveries SET state='accepted',run_id=? WHERE team_id=? AND id=?", req.ID, req.Team, req.delivery)
	if err != nil {
		return err
	}
	return attachHandoffTurn(ctx, tx, req.Team, req.delivery, req.ID)
}

func groupDeliveryID(team, post, bot string) string {
	return fmt.Sprintf("delivery-%x", sha256.Sum256([]byte(team+"\x00"+post+"\x00"+bot)))
}

// Shared transactional enqueue path. Trusted product commands supply explicit
// targets; only user messages resolve mentions from text.
func queueGroupPost(ctx context.Context, tx *sql.Tx, g Group, actor, id, text, kind string, targets []Bot, source ...string) error {
	if err := groupAuthority(ctx, tx, g.Team, actor, g.ID, true); err != nil {
		return err
	}
	return queueAuthorizedGroupPost(ctx, tx, g, actor, id, text, kind, targets, source...)
}

func queueAuthorizedGroupPost(ctx context.Context, tx *sql.Tx, g Group, actor, id, text, kind string, targets []Bot, source ...string) error {
	if len(targets) == 0 || strings.TrimSpace(text) == "" {
		return ErrGroupPost
	}
	var parent string
	if len(source) > 0 {
		parent = source[0]
	}
	if err := recordGroupWakes(ctx, tx, g, id, parent, targets); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO group_posts(team_id,id,group_id,actor,body,group_revision,kind) VALUES (?,?,?,?,?,?,?)", g.Team, id, g.ID, actor, text, g.deliveryRevision, kind); err != nil {
		return err
	}
	for _, b := range targets {
		if err := ensureGroupContextIdentity(ctx, tx, g.Team, actor, g.ID, b.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO group_deliveries(team_id,id,post_id,context_id,bot_name) VALUES (?,?,?,?,?)", g.Team, groupDeliveryID(g.Team, id, b.ID), id, groupContextID(g.Team, g.ID, b.ID), b.Name); err != nil {
			return err
		}
	}
	return nil
}
