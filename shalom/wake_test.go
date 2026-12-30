package shalom

import "testing"

func TestWakeWord(t *testing.T) {
	for text, want := range map[string]string{
		"Hey Shalom, open the side panel.":            "open the side panel.",
		"Ask Shalom to run the tests":                 "run the tests",
		"ask shalom what is going on":                 "what is going on",
		"Shalom, stop.":                               "stop.",
		"Hey, Salam. What's waiting?":                 "What's waiting?",
		"Hey Shalom.":                                 "",
		"Dinner is ready kids. Hey Shalom, mute this": "mute this",
	} {
		if !WakeWord(text) || AfterWake(text) != want {
			t.Errorf("%q: %v %q", text, WakeWord(text), AfterWake(text))
		}
	}
	for _, text := range []string{"Can you bring me the salad?", "", "I was telling her yesterday that Shalom is a nice name", "yes, go ahead"} {
		if WakeWord(text) {
			t.Errorf("%q isn't for it", text)
		}
	}
}
