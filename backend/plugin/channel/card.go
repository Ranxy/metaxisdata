package channel

// CardTone is the semantic tone of a card header. Adapters map it onto their
// native status color; the domain never names a provider template.
type CardTone string

const (
	// CardToneNeutral is an informational card with no status emphasis.
	CardToneNeutral CardTone = "neutral"
	// CardToneInfo highlights a transition in progress.
	CardToneInfo CardTone = "info"
	// CardToneSuccess reports a completed, successful outcome.
	CardToneSuccess CardTone = "success"
	// CardToneWarning asks for attention without blocking.
	CardToneWarning CardTone = "warning"
	// CardToneDanger reports a refusal, failure or stale state.
	CardToneDanger CardTone = "danger"
)

// CardButtonStyle is the semantic emphasis of a card button.
type CardButtonStyle string

const (
	// CardButtonDefault is an ordinary button.
	CardButtonDefault CardButtonStyle = "default"
	// CardButtonPrimary is the recommended action.
	CardButtonPrimary CardButtonStyle = "primary"
	// CardButtonDanger is a destructive or negative action.
	CardButtonDanger CardButtonStyle = "danger"
)

// CardLink is the optional product link rendered at the bottom of a card.
type CardLink struct {
	Text string
	URL  string
}

// CardButton is one clickable action. Payload is opaque to the adapter: it is
// rendered into the provider's button value and must come back verbatim as
// CardAction.ActionValue.
type CardButton struct {
	Label   string
	Style   CardButtonStyle
	Payload map[string]any
}

// CardSpec is the minimal provider-neutral card: a title, a semantic tone,
// body lines, an optional product link and buttons carrying opaque payloads.
type CardSpec struct {
	Title   string
	Tone    CardTone
	Lines   []string
	Link    *CardLink
	Buttons []CardButton
}
