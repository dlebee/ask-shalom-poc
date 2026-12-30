package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/shalom/tools"
)

// manage is what Shalom does with a session when asked to, by voice or in the chat: the actions of its menu. What
// takes the user's yes in Claude goes on after it returns, and Shalom tells how it went.
func (b *Backend) manage(p PaneRef, act, title string) (string, error) {
	var of []SessionView
	computer := false
	for _, a := range b.agents(context.Background()) {
		if p.Agent == "" && a.Computer {
			p.Target, p.Namespace, p.Agent = a.Target, a.Namespace, a.Name
		}
		if a.Target == p.Target && a.Namespace == p.Namespace && a.Name == p.Agent {
			of, computer = a.Sessions, a.Computer
		}
	}
	if !computer && (act == "take_over" || act == "give_back") {
		return "", errors.New("only sessions of the user's own computer change hands. The others are mine already")
	}
	if p.Session == tools.AllSessions {
		if act == "take_over" {
			return b.takeOverAll(p, of)
		}
		return b.giveBackAll(p, of)
	}
	var s *SessionView
	for i := range of {
		if of[i].Name == p.Session || s == nil && strings.EqualFold(of[i].Name, p.Session) {
			s = &of[i]
		}
	}
	if s == nil {
		return "", fmt.Errorf("%s has no session %q", p.Agent, p.Session)
	}
	p.Session = s.Name
	if act == "take_over" || act == "rename" || act == "not_done" { // to go on with it
		b.turnedTo(p)
	}
	switch act {
	case "take_over":
		switch {
		case s.Handover == session.HandedOver:
			return s.Name + " is with me already.", nil
		case s.Handover != session.CanHandOver:
			return "", errors.New(cantTake(*s))
		case atWork(s.State):
			return "", fmt.Errorf("%s is still at work, or asks something. It can be taken over once it has stopped", s.Name)
		}
		if s.Owner == session.InTerminal {
			return s.Name + " is with me now. It has ended in the terminal.", b.TakeOver(p)
		}
		return b.takeOver(p, []string{s.Name}, "Claude asks you now if I may take over "+s.Name+". Say yes there.")
	case "give_back":
		if s.Handover != session.HandedOver {
			return s.Name + " isn't mine, so there is nothing to give back.", nil
		}
		return s.Name + " is Claude's again.", b.GiveBack(p)
	case "done":
		return "Done with " + s.Name + " for now. It comes back when something happens in it.", b.SetDone(p, true)
	case "snooze":
		return b.snoozeFor(p, title)
	case "not_done":
		return s.Name + " is active again.", b.SetDone(p, false)
	case "rename":
		if title == "" {
			return "", errors.New("ask the user for the new name")
		}
		go func() {
			if to, err := b.Rename(p, title); err != nil {
				b.report(s.Name + " isn't renamed: " + strings.TrimSuffix(err.Error(), ".") + ".")
			} else {
				b.report(s.Name + " is called " + to.Session + " now.")
			}
		}()
		return "Renaming it to " + title + ". Claude may ask you first.", nil
	case "archive":
		// What goes with it is told in the menu, before it is done.
		if s.Worktree {
			return "", fmt.Errorf("%s works in a git worktree, and files can be lost with that. Archive it from its menu, which says what goes", s.Name)
		}
		for _, x := range of {
			if x.Parent == s.Name || x.From == s.Name {
				return "", fmt.Errorf("sessions were started from %s, and they can be archived with it. Archive it from its menu, which says what goes", s.Name)
			}
		}
		if atWork(s.State) {
			return "", fmt.Errorf("%s is still at work, or asks something", s.Name)
		}
		go func() {
			if _, err := b.Archive(p); err != nil {
				b.report(s.Name + " isn't archived: " + err.Error() + ".")
			} else {
				b.report(s.Name + " is archived.")
			}
		}()
		return "Archiving " + s.Name + ". Claude may ask you first.", nil
	}
	return "", fmt.Errorf("can't %s", act)
}

func cantTake(s SessionView) string {
	switch s.Owner {
	case session.InDesktop:
		return s.Name + " runs with an older version of the extension. Update it in Settings, then quit Claude and open it again"
	case session.InOther:
		return s.Name + " is open in another program on this Mac, and only sessions of Claude Desktop or of a terminal can be taken over"
	}
	return s.Name + " isn't open anywhere, so there is nothing to take over: just write to it"
}

// TakeOverAll has Claude ask the user for each session that can be taken over now, one after another.
func (b *Backend) TakeOverAll(p PaneRef) (string, error) {
	p.Session = tools.AllSessions
	return b.manage(p, "take_over", "")
}

func (b *Backend) takeOverAll(p PaneRef, of []SessionView) (string, error) {
	var now, busy, old []string
	for _, s := range of {
		switch {
		case s.Archived || s.Owner != session.InDesktop:
		case s.Handover != session.CanHandOver:
			old = append(old, s.Name)
		case atWork(s.State):
			busy = append(busy, s.Name)
		default:
			now = append(now, s.Name)
		}
	}
	var rest []string
	if len(busy) > 0 {
		rest = append(rest, "Still at work or asking something, so not now: "+strings.Join(busy, ", ")+".")
	}
	if len(old) > 0 {
		rest = append(rest, "These need Claude to be quit and opened again after the extension is updated in Settings: "+strings.Join(old, ", ")+".")
	}
	if len(now) == 0 {
		if len(rest) == 0 {
			return "No session is open in Claude Desktop, so there is nothing to take over.", nil
		}
		return "None can be taken over right now. " + strings.Join(rest, " "), nil
	}
	says := fmt.Sprintf("Claude asks you now about %s, one after another. Say yes there to each.", strings.Join(now, ", "))
	if len(now) == 1 {
		says = "Claude asks you now if I may take over " + now[0] + ". Say yes there."
	}
	return b.takeOver(p, now, strings.Join(append([]string{says}, rest...), " "))
}

// takeOver asks for the named sessions in the background, and returns says.
func (b *Backend) takeOver(p PaneRef, names []string, says string) (string, error) {
	b.mu.Lock()
	taking := b.taking
	b.taking = true
	b.mu.Unlock()
	if taking {
		return "", errors.New("Claude is still asking the user about another session. That one needs an answer first")
	}
	go func() {
		var got, not []string
		for i, name := range names {
			p.Session = name
			err := b.TakeOver(p)
			if err == nil {
				got = append(got, name)
				continue
			}
			not = append(not, name+": "+strings.TrimSuffix(err.Error(), ".")+".")
			if strings.Contains(err.Error(), "hasn't answered") { // the user isn't there
				if left := names[i+1:]; len(left) > 0 {
					not = append(not, "Not asked any more: "+strings.Join(left, ", ")+".")
				}
				break
			}
		}
		b.mu.Lock()
		b.taking = false
		b.mu.Unlock()
		var out []string
		if len(got) > 0 {
			out = append(out, "Now with me: "+strings.Join(got, ", ")+".")
		}
		if len(not) > 0 {
			out = append(out, "Not taken over. "+strings.Join(not, " "))
		}
		b.report(strings.Join(out, " "))
	}()
	return says, nil
}

func (b *Backend) giveBackAll(p PaneRef, of []SessionView) (string, error) {
	var got, not []string
	for _, s := range of {
		if s.Handover != session.HandedOver {
			continue
		}
		p.Session = s.Name
		if err := b.GiveBack(p); err != nil {
			not = append(not, err.Error()+".")
			continue
		}
		got = append(got, s.Name)
	}
	if len(got)+len(not) == 0 {
		return "I have none of Claude's sessions.", nil
	}
	if len(got) > 0 {
		not = append([]string{"Claude's again: " + strings.Join(got, ", ") + "."}, not...)
	}
	return strings.Join(not, " "), nil
}

// report has Shalom say how something went that was asked for a while ago.
func (b *Backend) report(text string) {
	e := b.entry("shalom", text, nil, nil)
	b.emit(EventChat, e)
	b.tell(e.ID, text)
}
