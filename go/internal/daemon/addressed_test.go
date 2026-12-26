package daemon

import (
	"strings"
	"testing"

	"github.com/slmoloch/rex-agent-runner/internal/config"
	"github.com/slmoloch/rex-agent-runner/internal/telegram"
)

func TestAddressed(t *testing.T) {
	sp := &sharedSpace{cfg: config.SharedChat{CallNames: []string{"rex", "бот"}}}
	bot := &telegram.User{ID: 900, IsBot: true, Username: "My_Bot"}
	human := &telegram.User{ID: 5}
	text := func(s string) *telegram.Message { return &telegram.Message{From: human, Text: s} }
	reply := func(to *telegram.Message) *telegram.Message {
		return &telegram.Message{From: human, Text: "ok do it", ReplyToMessage: to}
	}

	yes := map[string]*telegram.Message{
		"mention":                text("can you render it @my_bot ?"),
		"call name with comma":   text("Rex, render scene 3"),
		"call name with space":   text("rex render scene 3"),
		"call name alone":        text("REX"),
		"call name with at sign": text("@rex: go"),
		"non-latin call name":    text("Бот, сделай сцену"),
		"reply to the bot":       reply(&telegram.Message{From: bot, Text: "Done."}),
		"photo caption":          {From: human, Caption: "rex use this", Photo: []telegram.Photo{{FileID: "x"}}},
	}
	for name, m := range yes {
		if !sp.addressed(m, bot) {
			t.Errorf("%s: not treated as addressed", name)
		}
	}
	no := map[string]*telegram.Message{
		"plain chatter":              text("I think the monkey should be scarier"),
		"name mid-sentence":          text("let's ask rex later"),
		"word that starts with name": text("rexford called"),
		"reply to a person":          reply(&telegram.Message{From: human, Text: "hmm"}),
		"topic's implicit reply": reply(&telegram.Message{From: bot,
			ForumTopicCreated: &telegram.ForumTopicCreated{Name: "Script"}}),
	}
	for name, m := range no {
		if sp.addressed(m, bot) {
			t.Errorf("%s: wrongly treated as addressed", name)
		}
	}
	// Bot identity unknown (getMe failed): replies to any bot still count.
	if !sp.addressed(reply(&telegram.Message{From: bot}), nil) {
		t.Error("reply to a bot not recognised without bot identity")
	}
}

// Chatter is handed over once, as background, with the speaker labelled.
func TestSharedContextCarriesOverheardChatter(t *testing.T) {
	d, _ := newSharedDaemon(t)
	m := msgFrom(guestID, sharedID).Message
	m.From.FirstName = "Sam"
	o := d.originFor(m)

	d.overheard.add(o.target, "Alex: the monkey should be scarier")
	d.overheard.add(o.target, "Sam: agreed, darker eyes")
	got := d.sharedContext(m, o)
	for _, want := range []string{"Alex: the monkey should be scarier", "Sam: agreed, darker eyes",
		"not addressed to you", "[From Sam (collaborator)]"} {
		if !strings.Contains(got, want) {
			t.Errorf("context is missing %q:\n%s", want, got)
		}
	}
	if again := d.sharedContext(m, o); strings.Contains(again, "scarier") {
		t.Error("overheard chatter was delivered twice")
	}

	owner := msgFrom(ownerID, sharedID).Message
	if got := d.sharedContext(owner, d.originFor(owner)); !strings.Contains(got, "(owner)") {
		t.Errorf("owner not labelled: %q", got)
	}
	dm := msgFrom(ownerID, ownerID).Message
	if got := d.sharedContext(dm, d.originFor(dm)); got != "" {
		t.Errorf("ordinary chat got a shared prefix: %q", got)
	}

	for i := 0; i < maxOverheardLines+10; i++ {
		d.overheard.add("t", "x")
	}
	if n := len(d.overheard.take("t")); n != maxOverheardLines {
		t.Errorf("buffer holds %d lines, want cap %d", n, maxOverheardLines)
	}
}
