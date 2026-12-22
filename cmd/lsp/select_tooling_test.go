package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectCandidateCompletion uses Sema's primitive wait contracts, while
// ordinary body/argument selectors retain ordinary nonblocking observations.
// Rules: rules/concurrency/select.md — §§51,54,59.
func TestSelectCandidateCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, source  string
		want, exclude []string
	}{
		{"unfinished receiver", "fn F(rx: ref mut Receiver[int]) void { select { value := rx.| => { discard value } default => {} } }", []string{"Receive"}, []string{"TryReceive"}},
		{"receiver", "fn F(rx: ref mut Receiver[int]) void { select { value := rx.|Receive() => { discard value } default => {} } }", []string{"Receive"}, []string{"TryReceive", "Status", "ToString"}},
		{"sender", "fn F(tx: ref mut Sender[int]) void { select { value := tx.|Send(1) => { discard value } default => {} } }", []string{"Send", "SendRevocable"}, []string{"TrySend", "Status", "ToString"}},
		{"observer", "fn F(observer: ProcessObserver) void { select { value := observer.|Wait() => { discard value } default => {} } }", []string{"Wait"}, []string{"ID", "Name", "Status", "ToString"}},
		{"ordinary body", "fn F(rx: ref mut Receiver[int]) void { select { value := rx.Receive() => { discard value\n discard rx.|TryReceive() } default => {} } }", []string{"Receive", "TryReceive"}, nil},
		{"argument", "fn F(tx: ref mut Sender[int], rx: ref mut Receiver[int]) void { select { value := tx.Send(rx.|Len) => { discard value } default => {} } }", []string{"Receive", "TryReceive"}, nil},
		{"lookalike", "type Fake struct {}\nimpl Fake { fn Receive() int { return 1 } }\nfn F(fake: Fake) void { select { value := fake.|Receive() => { discard value } default => {} } }", nil, []string{"Receive", "ToString"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n\n" + tc.source + "\n"
			offset := strings.Index(source, "|")
			source = strings.Replace(source, "|", "", 1)
			uri := uriFromPath(filepath.Join(t.TempDir(), "select.sec"))
			items := completeSource(uri, source, offset)
			labels := map[string]bool{}
			for _, item := range items {
				labels[item.Label] = true
			}
			for _, name := range tc.want {
				if !labels[name] {
					t.Fatalf("missing %s: %v", name, labels)
				}
			}
			for _, name := range tc.exclude {
				if labels[name] {
					t.Fatalf("nonselectable %s offered: %v", name, labels)
				}
			}
		})
	}
}

// TestSelectOrdinaryOperationHoverAndNavigation preserves ordinary signatures,
// canonical member navigation and exact Option/channel-send result families.
// Rules: rules/concurrency/select.md — §§58–59.
func TestSelectOrdinaryOperationHoverAndNavigation(t *testing.T) {
	for _, tc := range []struct{ source, word, result string }{
		{"fn F(rx: ref mut Receiver[int]) void { select { value := rx.Receive() => { discard value } default => {} } }", "Receive", "Option[int]"},
		{"fn F(tx: ref mut Sender[int]) void { select { value := tx.Send(1) => { discard value } default => {} } }", "Send", "ChannelSendResult[int]"},
		{"fn F(tx: ref mut Sender[int]) void { select { value := tx.SendRevocable(1) => { discard value } default => {} } }", "SendRevocable", "ChannelRevocableSendResult[int]"},
		{"fn F(observer: ProcessObserver) void { select { value := observer.Wait() => { discard value } default => {} } }", "Wait", "ProcessStatus"},
	} {
		t.Run(tc.word, func(t *testing.T) {
			source := "module main\n\n" + tc.source + "\n"
			uri := uriFromPath(filepath.Join(t.TempDir(), "select.sec"))
			pos := offsetPosition(source, strings.Index(source, "."+tc.word)+1)
			hover, ok := hoverForSource(uri, source, pos)
			if !ok || !strings.Contains(hover.Contents.Value, tc.result) || !strings.Contains(hover.Contents.Value, "Selectable primitive wait") {
				t.Fatalf("hover: %+v %v", hover, ok)
			}
			locations := definitionsForSource(uri, source, pos)
			if len(locations) != 1 {
				t.Fatalf("navigation: %v", locations)
			}
			text, ok := compilerKnownDefinitionText(locations[0].URI)
			if !ok || !strings.Contains(text, tc.word) || !strings.Contains(text, tc.result) || strings.Contains(text, "select-only") {
				t.Fatalf("ordinary definition lost: %s %v", text, ok)
			}
		})
	}
}

// TestSelectNonWaitingHover never relabels an ordinary Try* operation as a
// primitive wait, including one written as an invalid select candidate.
// Rules: rules/concurrency/select.md — §§58(2),59(2).
func TestSelectNonWaitingHover(t *testing.T) {
	source := "module main\nfn F(rx: ref mut Receiver[int]) void { select { value := rx.TryReceive() => { discard value } default => {} } }\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "select.sec"))
	pos := offsetPosition(source, strings.Index(source, "TryReceive"))
	hover, ok := hoverForSource(uri, source, pos)
	if !ok || strings.Contains(hover.Contents.Value, "Selectable primitive wait") {
		t.Fatalf("non-waiting hover: %+v %v", hover, ok)
	}
}

// TestSelectKeywordHoverAndRuleNavigation reuses the ordinary await/join
// keyword contracts with compiler-resolved result and handle facts.
// Rules: rules/concurrency/select.md — §§58–59.
func TestSelectKeywordHoverAndRuleNavigation(t *testing.T) {
	for _, tc := range []struct{ operation, want string }{
		{"join work", "join capability"},
		{"value := await work", "TaskOutcome[int]"},
	} {
		source := `module main
fn Calculate() int { return 1 }
fn F() void {
 let work := try spawn Calculate() { Err(_) => { return } }
 select {
 ` + tc.operation + ` => { `
		if strings.Contains(tc.operation, "await") {
			source += "discard value"
		}
		source += ` }
 }
}
`
		uri := uriFromPath(filepath.Join(t.TempDir(), "select.sec"))
		word := "join"
		if strings.Contains(tc.operation, "await") {
			word = "await"
		}
		pos := offsetPosition(source, strings.Index(source, word+" work"))
		hover, ok := hoverForSource(uri, source, pos)
		if !ok || !strings.Contains(hover.Contents.Value, tc.want) {
			t.Fatalf("%s hover: %+v %v", word, hover, ok)
		}
		locations := definitionsForSource(uri, source, pos)
		if len(locations) != 1 {
			t.Fatalf("%s navigation: %v", word, locations)
		}
		definition, ok := compilerKnownDefinitionText(locations[0].URI)
		if !ok || !strings.Contains(definition, word) || !strings.Contains(definition, "rules/concurrency/select.md") || strings.Contains(definition, "fn "+word) {
			t.Fatalf("keyword rule: %s %v", definition, ok)
		}
	}
}
