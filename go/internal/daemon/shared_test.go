package daemon

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/slmoloch/rex-agent-runner/internal/config"
	"github.com/slmoloch/rex-agent-runner/internal/session"
	"github.com/slmoloch/rex-agent-runner/internal/telegram"
)

const (
	ownerID  = 5
	guestID  = 77
	sharedID = -100999
)

func newSharedDaemon(t *testing.T) (*Daemon, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{SharedChats: []config.SharedChat{
		{Name: "video", ChatID: sharedID, Workdir: dir, AllowedUserIDs: []int64{guestID}},
		{Name: "broken", ChatID: -100111, Workdir: filepath.Join(dir, "missing")},
	}}
	d := newTestDaemon(t)
	d.allowed = map[int64]struct{}{ownerID: {}}
	d.shared = loadSharedSpaces(cfg)
	return d, dir
}

func msgFrom(user, chat int64) telegram.Update {
	return telegram.Update{Message: &telegram.Message{
		From: &telegram.User{ID: user},
		Chat: telegram.Chat{ID: chat, Type: "group"},
		Text: "hi",
	}}
}

// A guest may write in the shared chat and nowhere else — in particular not
// in a DM with the bot, which would be the owner's main session.
func TestGuestIsAuthorizedOnlyInSharedChat(t *testing.T) {
	d, _ := newSharedDaemon(t)
	cases := []struct {
		name       string
		user, chat int64
		want       bool
	}{
		{"guest in shared chat", guestID, sharedID, true},
		{"guest in DM", guestID, guestID, false},
		{"guest in another group", guestID, -100123, false},
		{"guest in a chat whose config was rejected", guestID, -100111, false},
		{"stranger in shared chat", 999, sharedID, false},
		{"owner in shared chat", ownerID, sharedID, true},
		{"owner in DM", ownerID, ownerID, true},
	}
	for _, c := range cases {
		if got := d.authorized(msgFrom(c.user, c.chat)); got != c.want {
			t.Errorf("%s: authorized = %v, want %v", c.name, got, c.want)
		}
	}
}

// Messages in a shared chat must never resolve to the main session, and the
// turn must run in the shared folder with the shared instructions.
func TestSharedChatGetsItsOwnSessionAndFolder(t *testing.T) {
	d, dir := newSharedDaemon(t)

	o := d.originFor(msgFrom(guestID, sharedID).Message)
	if o.target == session.Main || !session.IsTopicTarget(o.target) {
		t.Fatalf("shared chat target = %q, want a per-chat target", o.target)
	}
	if dm := d.originFor(msgFrom(ownerID, ownerID).Message); dm.target != session.Main {
		t.Fatalf("DM target = %q, want main", dm.target)
	}

	// With the Telegram origin, and without it (daily reset, callbacks).
	for _, sp := range []*sharedSpace{
		d.spaceFor(o.target, "", "", &o),
		d.spaceFor(o.target, "", "", nil),
	} {
		if sp == nil || sp.workdir != dir {
			t.Fatalf("spaceFor = %+v, want the shared space in %s", sp, dir)
		}
	}
	if sp := d.spaceFor(session.Main, "", "", nil); sp != nil {
		t.Fatal("main session resolved to a shared space")
	}

	// A helper session dispatched from the shared chat stays in its folder.
	d.sessions.SetID(o.target, "sess-shared", "")
	if sp := d.spaceFor("new", "", "sess-shared", nil); sp == nil || sp.workdir != dir {
		t.Fatal("helper dispatched from the shared chat left the shared folder")
	}

	root, inbox := d.filesFor(o)
	if root != dir || inbox != filepath.Join(dir, "inbox") {
		t.Fatalf("filesFor = %q, %q", root, inbox)
	}

	prompt := d.shared[sharedID].systemPrompt()
	if !strings.Contains(prompt, dir) || !strings.Contains(prompt, "Work only inside that folder") {
		t.Fatal("shared system prompt is missing the folder rule")
	}
}

// Two topics of a shared forum get separate sessions, both inside the space.
func TestSharedForumTopicsAreSeparate(t *testing.T) {
	d, _ := newSharedDaemon(t)
	a := d.originFor(topicMessage(sharedID, 11, "a", "Script"))
	b := d.originFor(topicMessage(sharedID, 22, "b", "Edit"))
	if a.target == b.target {
		t.Fatalf("two topics share target %q", a.target)
	}
	if d.spaceFor(a.target, "", "", nil) == nil || d.spaceFor(b.target, "", "", nil) == nil {
		t.Fatal("forum topic of a shared chat lost its space")
	}
}
