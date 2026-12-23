package feishu

import (
	"encoding/json"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

// RenderCard renders a neutral card spec as a Feishu interactive card JSON
// string. The approval card is the only card the product sends today; the layout
// matches the one the domain rendered before the adapter boundary so existing
// cards keep their appearance.
func RenderCard(spec channel.CardSpec) (string, error) {
	elements := []any{
		map[string]any{
			"tag":  "div",
			"text": map[string]any{"tag": "plain_text", "content": strings.Join(spec.Lines, "\n")},
		},
	}
	if spec.Link != nil && strings.TrimSpace(spec.Link.URL) != "" {
		text := strings.TrimSpace(spec.Link.Text)
		if text == "" {
			text = spec.Link.URL
		}
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": "[" + text + "](" + spec.Link.URL + ")",
		})
	}
	if len(spec.Buttons) > 0 {
		actions := make([]any, 0, len(spec.Buttons))
		for _, button := range spec.Buttons {
			payload := button.Payload
			if payload == nil {
				payload = map[string]any{}
			}
			actions = append(actions, map[string]any{
				"tag":   "button",
				"type":  cardButtonType(button.Style),
				"text":  map[string]any{"tag": "plain_text", "content": button.Label},
				"value": payload,
			})
		}
		elements = append(elements, map[string]any{"tag": "action", "actions": actions})
	}
	card := map[string]any{
		// Feishu only applies a PATCH to a card whose config declares
		// update_multi in both the sent and the replacement card; without it
		// the API accepts the update but the recipient's card keeps the old
		// content and its buttons stay clickable.
		"config": map[string]any{"wide_screen_mode": true, "update_multi": true},
		"header": map[string]any{
			"title":    map[string]any{"tag": "plain_text", "content": spec.Title},
			"template": cardTemplate(spec.Tone),
		},
		"elements": elements,
	}
	encoded, err := json.Marshal(card)
	if err != nil {
		return "", &channel.APIError{
			Provider: channel.ProviderFeishu,
			Kind:     channel.ErrorKindInvalid,
			Message:  "encode card: " + err.Error(),
		}
	}
	return string(encoded), nil
}

// cardTemplate maps the neutral tone onto Feishu's header template colors.
func cardTemplate(tone channel.CardTone) string {
	switch tone {
	case channel.CardToneNeutral:
		return "grey"
	case channel.CardToneInfo:
		return "blue"
	case channel.CardToneSuccess:
		return "green"
	case channel.CardToneWarning:
		return "orange"
	case channel.CardToneDanger:
		return "red"
	default:
		return "grey"
	}
}

// cardButtonType maps the neutral button style onto Feishu's button types.
func cardButtonType(style channel.CardButtonStyle) string {
	switch style {
	case channel.CardButtonDefault:
		return "default"
	case channel.CardButtonPrimary:
		return "primary"
	case channel.CardButtonDanger:
		return "danger"
	default:
		return "default"
	}
}
