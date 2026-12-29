package shalom

import "github.com/dlebee/ask-shalom-poc/pictures"

// Picture is one that the user sent with a message.
type Picture struct {
	Mime string
	Data []byte
}

const (
	lookBack     = 3 // messages of the user: older pictures aren't looked at again, each costs time
	mostPictures = 6
)

// Blind goes to a model that can't look at pictures, after a message that has some.
const Blind = " (You can't see pictures: pass them on, or say so if you are asked about them yourself.)"

// Pictures are the ones in the user's latest messages, by the index of the message.
func Pictures(msgs []Message) map[int][]Picture {
	out := map[int][]Picture{}
	users, n := 0, 0
	for i := len(msgs) - 1; i >= 0 && users < lookBack && n < mostPictures; i-- {
		if msgs[i].Role != "user" {
			continue
		}
		users++
		for _, p := range pictures.In(msgs[i].Content) {
			if data, mime, err := pictures.Open(p); err == nil && n < mostPictures {
				out[i] = append(out[i], Picture{Mime: mime, Data: data})
				n++
			}
		}
	}
	return out
}

// Unseen tells a model that can't look at them.
func Unseen(msgs []Message) []Message {
	out := append([]Message(nil), msgs...)
	for i, m := range out {
		if m.Role == "user" && len(pictures.In(m.Content)) > 0 {
			out[i].Content += Blind
		}
	}
	return out
}
