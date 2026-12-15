package acme

import (
	"encoding/json"
	"strings"
	"testing"
)

func jsonUnmarshalImpl(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// FuzzResponseDecoding exercises the client against malformed ACME
// server responses: bad JSON, wrong types, hostile problem documents,
// giant status strings, bad URLs. Every response must fail cleanly —
// no panic, no unbounded state, no path where server-controlled text
// reaches exec or the filesystem.
func FuzzResponseDecoding(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"status":"valid"}`))
	f.Add([]byte(`{"status":"` + strings.Repeat("A", 100000) + `"}`))
	f.Add([]byte(`{"certificate":"http://[::1]/../../etc"}`))
	f.Add([]byte(`{"type":"urn:ietf:params:acme:error:badNonce","detail":"` + "\x00\x01" + `"}`))
	f.Add([]byte(`{"authorizations":["http://x"],"finalize":"y","status":123}`))
	f.Add([]byte(`{"challenges":[{"type":"http-01","url":"http://x/","token":""}]}`))
	f.Add([]byte("not-json\x00\x01\x02"))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Problem-document decode path (isBadNonce + status fields).
		_ = isBadNonce(data)
		// Order/authorization decode path: reuse the exported
		// json.Unmarshal surface through small typed structs the
		// transport uses. Parse must not panic on any input.
		var o Order
		_ = jsonUnmarshal(data, &o)
		var a Authorization
		_ = jsonUnmarshal(data, &a)
		var d DirectoryEntry
		_ = jsonUnmarshal(data, &d)
	})
}

func jsonUnmarshal(data []byte, v any) error {
	return jsonUnmarshalImpl(data, v)
}
