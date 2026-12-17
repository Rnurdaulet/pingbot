package state

// Button is an inline keyboard button (Telegram callback_data).
type Button struct {
	Label string
	Data  string
}

// Message is an outbound alert/notification.
type Message struct {
	Text    string
	HTML    bool
	Buttons [][]Button
	// Kind says which event this is, so it can be switched off in the UI.
	// Empty means a system message that is always sent.
	Kind Kind
}

// Kind is an alert type that can be turned on or off.
type Kind string

const (
	KindDown   Kind = "down"   // target went DOWN
	KindUp     Kind = "up"     // target recovered from DOWN
	KindSlow   Kind = "slow"   // slower than max_latency_ms, and back to normal
	KindCert   Kind = "cert"   // certificate expires soon, and renewed
	KindRemind Kind = "remind" // still down or degraded
	KindFlap   Kind = "flap"   // flapping started or ended
)

// Kinds lists every switchable alert type in display order.
var Kinds = []Kind{KindDown, KindUp, KindSlow, KindCert, KindRemind, KindFlap}

// Notifier delivers alert messages (Telegram, etc.).
type Notifier interface {
	SendMessage(msg Message) error
}
