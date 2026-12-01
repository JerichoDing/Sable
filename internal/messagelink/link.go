// Package messagelink identifies a message in a locally owned conversation.
// A link never carries an authorization decision or message contents.
package messagelink

import (
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"sable/internal/appenv"
)

type Location struct {
	ProjectRoot string
	SessionID   string
	EntryID     string
	TeamID      string
	ContextID   string
}

func Scheme(env appenv.Env) string {
	switch env {
	case appenv.Dev:
		return "sable-dev"
	case appenv.Test:
		return "sable-test"
	case appenv.Production:
		return "sable"
	default:
		return ""
	}
}

func validID(value string, limit int) bool {
	if value == "" || len(value) > limit || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (l Location) validate() error {
	if !filepath.IsAbs(l.ProjectRoot) || filepath.Clean(l.ProjectRoot) != l.ProjectRoot || len(l.ProjectRoot) > 4096 || !utf8.ValidString(l.ProjectRoot) || strings.IndexFunc(l.ProjectRoot, unicode.IsControl) >= 0 {
		return errors.New("无效的项目路径")
	}
	if !validID(l.SessionID, 128) || !validID(l.EntryID, 128) {
		return errors.New("无效的消息标识")
	}
	if (l.TeamID == "") != (l.ContextID == "") {
		return errors.New("无效的团队会话范围")
	}
	if l.TeamID != "" && (!validID(l.TeamID, 128) || !validID(l.ContextID, 128)) {
		return errors.New("无效的团队会话范围")
	}
	return nil
}

func Encode(env appenv.Env, l Location) (string, error) {
	if Scheme(env) == "" {
		return "", errors.New("无效的应用环境")
	}
	if err := l.validate(); err != nil {
		return "", err
	}
	q := url.Values{"project": {l.ProjectRoot}, "session": {l.SessionID}, "entry": {l.EntryID}}
	if l.TeamID != "" {
		q.Set("team", l.TeamID)
		q.Set("context", l.ContextID)
	}
	link := (&url.URL{Scheme: Scheme(env), Host: "message", RawQuery: q.Encode()}).String()
	if len(link) > 8192 {
		return "", errors.New("消息链接过长")
	}
	return link, nil
}

func Parse(env appenv.Env, raw string) (Location, error) {
	var result Location
	if len(raw) > 8192 || Scheme(env) == "" {
		return result, errors.New("无效的消息链接")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != Scheme(env) || u.Host != "message" || u.User != nil || u.Path != "" || u.Fragment != "" || u.Opaque != "" {
		return result, errors.New("无效的消息链接")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return result, errors.New("无效的消息链接")
	}
	for key, values := range q {
		if (key != "project" && key != "session" && key != "entry" && key != "team" && key != "context") || len(values) != 1 {
			return result, errors.New("无效的消息链接")
		}
	}
	_, hasTeam := q["team"]
	_, hasContext := q["context"]
	if hasTeam != hasContext || (hasTeam && (q.Get("team") == "" || q.Get("context") == "")) {
		return result, errors.New("无效的消息链接")
	}
	result = Location{ProjectRoot: q.Get("project"), SessionID: q.Get("session"), EntryID: q.Get("entry"), TeamID: q.Get("team"), ContextID: q.Get("context")}
	if err := result.validate(); err != nil {
		return Location{}, err
	}
	return result, nil
}
