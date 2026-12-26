package connectorworker

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	api "zbot/daemon/server/apigen/worker"
)

type eventFrame struct {
	Type   api.ConnectorWorkerEventType `json:"type"`
	Source json.RawMessage              `json:"source"`
	Data   json.RawMessage              `json:"data"`
}

type decodedEvent struct {
	kind      api.ConnectorWorkerEventType
	source    map[string]string
	resource  string
	canonical []byte
	bytes     int
}

func readEvent(w http.ResponseWriter, r *http.Request, limit int) (decodedEvent, api.ConnectorWorkerProblemCode) {
	media, parameters, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || !utf8Media(parameters) {
		return decodedEvent{}, api.UnsupportedMediaType
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(limit)))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return decodedEvent{}, api.PayloadTooLarge
	}
	if err != nil || checkDocument(raw, true) != nil || !validUnicodeEscapes(raw) {
		return decodedEvent{}, api.InvalidInput
	}
	var frame eventFrame
	if json.Unmarshal(raw, &frame) != nil || frame.Source == nil || frame.Data == nil {
		return decodedEvent{}, api.InvalidInput
	}
	event := decodedEvent{kind: frame.Type, source: make(map[string]string), bytes: len(raw)}
	switch frame.Type {
	case api.MessageReceived:
		var message api.ConnectorWorkerMessageEvent
		if !checkFieldNames(raw, reflect.TypeFor[api.ConnectorWorkerMessageEvent]()) || json.Unmarshal(raw, &message) != nil ||
			!providerID(message.Source.ConversationId) || !providerID(message.Data.MessageId) || !validEventText(message.Data.Text) ||
			!event.add("scope_id", message.Source.ScopeId) || !event.add("thread_id", message.Source.ThreadId) ||
			!event.add("sender_id", message.Source.SenderId) {
			return decodedEvent{}, api.InvalidInput
		}
		event.source["conversation_id"] = message.Source.ConversationId
		event.canonical, err = json.Marshal(message)
	case api.ResourceChanged:
		var resource api.ConnectorWorkerResourceEvent
		if !checkFieldNames(raw, reflect.TypeFor[api.ConnectorWorkerResourceEvent]()) ||
			json.Unmarshal(raw, &resource) != nil || !identifier.MatchString(resource.Data.Resource.Kind) ||
			!providerID(resource.Data.Resource.Id) || !resource.Data.Change.Valid() || !event.add("scope_id", resource.Source.ScopeId) {
			return decodedEvent{}, api.InvalidInput
		}
		event.source["resource_kind"] = resource.Data.Resource.Kind
		event.resource = resource.Data.Resource.Id
		event.canonical, err = json.Marshal(resource)
	default:
		return decodedEvent{}, api.InvalidInput
	}
	if err != nil {
		return decodedEvent{}, api.InvalidInput
	}
	return event, ""
}

func (event *decodedEvent) add(key string, value *string) bool {
	if value == nil {
		return true
	}
	if !providerID(*value) {
		return false
	}
	event.source[key] = *value
	return true
}

func providerID(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 256
}

func validEventText(value string) bool {
	return utf8.RuneCountInString(value) <= 65536 && strings.IndexFunc(value, func(r rune) bool {
		return !unicode.IsSpace(r) && r != '\uFEFF'
	}) >= 0
}

// The JSON scanner has already checked escape syntax. Go's JSON decoder
// replaces unpaired surrogate escapes, so check pairing before decoding.
func validUnicodeEscapes(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		unit, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if unit >= 0xdc00 && unit <= 0xdfff {
			return false
		}
		if unit >= 0xd800 && unit <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			next, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || next < 0xdc00 || next > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}
