package chat

import (
	"github.com/egoist/mygo/ui"

	"mygo-pilot/internal/business"
	"mygo-pilot/internal/whale"
)

// Avatar state is a projection of existing Pi events, never an agent runtime.
// AwaitingUser reports an active prompt in this particular context; it does
// not infer attention from a previous failure or from the Bot's other runs.
func (ch *Chat) AwaitingUser() bool { return ch.perm != nil || ch.question != nil }

// AwaitingRunReconciliation is scoped to this context and excludes a newer
// active run, so an old interrupted result cannot mask a new submission.
func (ch *Chat) AwaitingRunReconciliation() bool {
	return ch.team != nil && !ch.runActive && (ch.team.run.State == "interrupted" || ch.team.run.State == "needs_attention")
}

// LiveAvatarActivity excludes old completed and failed runs, which belong to
// the persisted roster projection, while exposing the current tool phase.
func (ch *Chat) LiveAvatarActivity() (whale.State, bool) {
	if ch.AwaitingUser() || !(ch.compacting || ch.streaming()) {
		return whale.Idle, false
	}
	return ch.whaleState(), true
}

// AvatarState shares the conversation's current presentation with controls
// outside the chat view, including its appearance picker.
func (ch *Chat) AvatarState() whale.State { return ch.whaleState() }

// Unread reports whether a background run finished without the user viewing this session yet.
func (ch *Chat) Unread() bool { return ch.unread }

// LastOutcome reports the most recent run completion outcome ("succeeded", "failed", etc.).
func (ch *Chat) LastOutcome() string { return ch.lastOutcome }

func (ch *Chat) whaleState() whale.State {
	s := business.ActivitySnapshot{
		AwaitingUser: ch.AwaitingUser(), Compacting: ch.compacting, Streaming: ch.streaming(),
	}
	if ch.team != nil && (!ch.runActive || ch.runID == ch.team.run.ID) {
		s.TeamRunState = ch.team.run.State
	}
	if s.Streaming {
		if m := ch.streamingReply(); m != nil {
			s.HasText = m.text != ""
			for i := len(m.tools) - 1; i >= 0; i-- {
				if m.tools[i].state == toolRunning {
					s.RunningTool = &m.tools[i].name
					break
				}
			}
		}
	}
	return whale.State(s.State())
}

// SetAvatarLook changes presentation without resetting the session or draft.
func (ch *Chat) SetAvatarLook(look whale.Look) {
	ch.avatarLook, _ = whale.NormalizeLook(look)
}
func (ch *Chat) SetCharacterMotion(m whale.Motion) {
	ch.characterMotion = whale.MotionPreference(m.Preference())
}
func (ch *Chat) CharacterMotion() whale.Motion { return ch.characterMotion }

func (ch *Chat) avatarView(c *ui.Context, o whale.Options) ui.Element {
	o.Look = ch.AvatarLook()
	o.Motion = ch.characterMotion
	if o.Live && o.ID == "" {
		o.ID = ch.currentSessionID()
		if ch.team != nil {
			o.ID = ch.team.binding.Team + "\x00" + ch.team.binding.Bot
		}
	}
	return whale.View(c, o)
}

func (ch *Chat) AvatarLook() whale.Look {
	if ch.AvatarLookup != nil && ch.SessionID() != "" {
		return ch.AvatarLookup(ch.ProjectRoot(), ch.SessionID())
	}
	return ch.avatarLook
}
func (ch *Chat) SessionID() string             { return ch.currentSessionID() }
func (ch *Chat) SetRolePurpose(purpose string) { ch.rolePurpose = purpose }
func (ch *Chat) RolePurpose() string {
	if ch.PurposeLookup != nil && ch.SessionID() != "" {
		return ch.PurposeLookup(ch.ProjectRoot(), ch.SessionID())
	}
	return ch.rolePurpose
}
func (ch *Chat) sessionAvatarLook(s sessionMeta) whale.Look {
	root := s.projectRoot
	if root == "" {
		root = ch.ProjectRoot()
	}
	if s.teamSession && ch.manager != nil {
		if target := ch.manager.views[s.id]; target != nil && target.team != nil && target.projectRoot == root {
			return target.AvatarLook()
		}
	}
	if ch.AvatarLookup != nil {
		return ch.AvatarLookup(root, s.id)
	}
	if ch.manager != nil {
		if target := ch.manager.views[s.id]; target != nil {
			return target.AvatarLook()
		}
	}
	return ch.AvatarLook()
}

// CanControlComputer is read on the UI thread before a native grant.
func (ch *Chat) CanControlComputer() bool {
	return ch.SessionID() != "" && !ch.planMode && !ch.history.only
}
