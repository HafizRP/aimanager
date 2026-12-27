package proxy

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestInjectDefaultStreamFalse(t *testing.T) {
	t.Run("injects when stream omitted on chat request", func(t *testing.T) {
		in := []byte(`{"model":"main","messages":[{"role":"user","content":"hi"}],"temperature":0.5,"max_tokens":128000}`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		var got map[string]interface{}
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("output not valid JSON: %v", err)
		}
		if s, ok := got["stream"].(bool); !ok || s {
			t.Fatalf("stream not injected as false: %v", got["stream"])
		}
		if got["max_tokens"] != float64(128000) {
			t.Fatalf("numeric fidelity lost: %v", got["max_tokens"])
		}
		if got["model"] != "main" {
			t.Fatalf("model lost: %v", got["model"])
		}
	})

	t.Run("preserves other fields byte-for-byte", func(t *testing.T) {
		in := []byte(`{"model":"main","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_object"}}`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(out, &raw); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if string(raw["response_format"]) != `{"type":"json_object"}` {
			t.Fatalf("nested field altered: %s", raw["response_format"])
		}
	})

	t.Run("leaves explicit stream true untouched", func(t *testing.T) {
		in := []byte(`{"model":"main","messages":[],"stream":true}`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("body modified: %s", out)
		}
	})

	t.Run("leaves explicit stream false untouched", func(t *testing.T) {
		in := []byte(`{"model":"main","messages":[],"stream":false}`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("body modified: %s", out)
		}
	})

	t.Run("leaves non-chat bodies untouched", func(t *testing.T) {
		in := []byte(`{"model":"text-embed","input":"hello"}`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("body modified: %s", out)
		}
	})

	t.Run("leaves invalid JSON untouched", func(t *testing.T) {
		in := []byte(`not-json`)
		out := injectDefaultStreamFalse(in, mustJSONMap(t, in))
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("body modified: %s", out)
		}
	})

	t.Run("nil reqBodyMap untouched", func(t *testing.T) {
		in := []byte(`{"messages":[]}`)
		out := injectDefaultStreamFalse(in, nil)
		if !reflect.DeepEqual(out, in) {
			t.Fatalf("body modified: %s", out)
		}
	})
}

func mustJSONMap(t *testing.T, b []byte) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}
