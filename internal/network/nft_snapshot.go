package network

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
)

const maxNFTSnapshotBytes = 512 << 10

// OwnedTable is the exclusively enrolled network-core table. The firewall
// rule module owns a separate table (fwrules.TableName) decoded through the
// same contract via DecodeNFTSnapshotForTable.
const OwnedTable = "duckos"

// NFTSnapshot is kernel readback of the exclusively enrolled inet/duckos table.
// It belongs in the private Agent recovery journal, never in mutation input.
// Empty Objects means the table was absent, not that observation failed.
type NFTSnapshot struct {
	Objects []json.RawMessage `json:"objects"`
}

func DecodeNFTSnapshot(raw []byte) (NFTSnapshot, error) {
	return DecodeNFTSnapshotForTable(raw, OwnedTable)
}

// DecodeNFTSnapshotForTable decodes an `nft --json list table` readback that
// must belong to exactly one owned table: the named inet table, with chains
// and rules scoped to it. Any object outside that table, any malformed or
// unsupported object, and any incomplete envelope fails closed.
func DecodeNFTSnapshotForTable(raw []byte, table string) (NFTSnapshot, error) {
	var wire struct {
		NFTables *[]json.RawMessage `json:"nftables"`
	}
	if len(raw) > maxNFTSnapshotBytes {
		return NFTSnapshot{}, errors.New("nft snapshot exceeds limit")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&wire) != nil || d.Decode(new(any)) != io.EOF || wire.NFTables == nil {
		return NFTSnapshot{}, errors.New("invalid nft snapshot")
	}
	s := NFTSnapshot{Objects: []json.RawMessage{}}
	for _, rawObject := range *wire.NFTables {
		var object map[string]json.RawMessage
		if json.Unmarshal(rawObject, &object) != nil || len(object) != 1 {
			return NFTSnapshot{}, errors.New("invalid nft object")
		}
		if _, ok := object["metainfo"]; ok {
			continue
		}
		s.Objects = append(s.Objects, append(json.RawMessage(nil), rawObject...))
	}
	return s, s.validateForTable(table)
}

func (s NFTSnapshot) Validate() error {
	return s.validateForTable(OwnedTable)
}

func (s NFTSnapshot) validateForTable(table string) error {
	if len(s.Objects) > 4096 {
		return errors.New("too many nft objects")
	}
	tables := 0
	total := 0
	for _, raw := range s.Objects {
		total += len(raw)
		if total > maxNFTSnapshotBytes {
			return errors.New("nft snapshot exceeds limit")
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil || len(object) != 1 {
			return errors.New("invalid nft object")
		}
		for kind, body := range object {
			var scope struct {
				Family string `json:"family"`
				Name   string `json:"name"`
				Table  string `json:"table"`
			}
			if json.Unmarshal(body, &scope) != nil || scope.Family != "inet" {
				return errors.New("nft object outside owned family")
			}
			switch {
			case kind == "table":
				if scope.Name != table {
					return errors.New("nft table outside owned scope")
				}
				tables++
			case scope.Table != table:
				return errors.New("nft object outside owned table")
			case kind == "chain" || kind == "rule":
				// chains and rules are the renderer's everyday objects
			case kind == "set" && table == OwnedTable && (scope.Name == "tunnel_nets" || scope.Name == "tunnel_nets6"):
				// The declared tunnelled-client sets are the ONE owned
				// non-chain object family the renderer places in the
				// managed table (live witness: outputs/codex-handoff-
				// da7dbeb-reaccept — the first ordinary apply on the new
				// render rolled back at the readback because the set was
				// not part of this contract). Any other set stays
				// foreign.
			default:
				return errors.New("unsupported nft recovery object")
			}
		}
	}
	if (len(s.Objects) > 0 && tables != 1) || tables > 1 {
		return errors.New("ambiguous nft table snapshot")
	}
	return nil
}

// Fingerprint ignores kernel-assigned handles and changing packet counters,
// while retaining rule order and every other observed expression/attribute.
func (s NFTSnapshot) Fingerprint() (string, error) {
	objects, err := s.stableObjects()
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(objects)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// WithoutCommentRules drops rule objects whose comment carries the
// given marker (agent-owned inserts inside the engine-rendered chain).
// Everything else — tables, chains, unmarked rules — passes through.
func (s NFTSnapshot) WithoutCommentRules(marker string) NFTSnapshot {
	out := NFTSnapshot{Objects: make([]json.RawMessage, 0, len(s.Objects))}
	for _, raw := range s.Objects {
		var probe struct {
			Rule *struct {
				Comment string `json:"comment,omitempty"`
			} `json:"rule"`
		}
		if json.Unmarshal(raw, &probe) == nil && probe.Rule != nil &&
			strings.Contains(probe.Rule.Comment, marker) {
			continue
		}
		out.Objects = append(out.Objects, raw)
	}
	return out
}

func (s NFTSnapshot) stableObjects() ([]any, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	objects := make([]any, 0, len(s.Objects))
	for _, raw := range s.Objects {
		var object map[string]map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&object); err != nil {
			return nil, err
		}
		for kind, body := range object {
			delete(body, "handle")
			if kind == "rule" {
				if expressions, ok := body["expr"].([]any); ok {
					for _, expression := range expressions {
						if expr, ok := expression.(map[string]any); ok {
							if counter, ok := expr["counter"].(map[string]any); ok {
								counter["packets"] = json.Number("0")
								counter["bytes"] = json.Number("0")
							}
						}
					}
				}
			}
		}
		objects = append(objects, object)
	}
	// Canonical object order: the kernel enumerates the table's objects
	// interleaved, and an installed forwarding barrier lands between the
	// chains and a declared set in one capture while the guarded
	// expectation inserts it before the first rule — two captures of one
	// logical table must fingerprint identically regardless of that
	// interleaving (live witness: outputs/codex-handoff-da7dbeb-reaccept
	// — the network recovery latched "managed firewall differs" because
	// the barrier chain sat on opposite sides of the tunnel_nets set in
	// the recorded and live captures). Group by kind — tables, sets,
	// chains, then rules in capture order (the rules' relative order IS
	// the semantic chain order) — and every comparison downstream
	// (apply drift, boot verify, recovery verify) sees one canonical
	// form.
	rank := func(object map[string]map[string]any) int {
		for kind := range object {
			switch kind {
			case "table":
				return 0
			case "set":
				return 1
			case "chain":
				return 2
			}
		}
		return 3
	}
	sort.SliceStable(objects, func(i, j int) bool {
		return rank(objects[i].(map[string]map[string]any)) < rank(objects[j].(map[string]map[string]any))
	})
	return objects, nil
}

// RestoreBatch is accepted only from captured private recovery evidence. It
// cannot address any other table or emit command wrappers from a client.
func (s NFTSnapshot) RestoreBatch() ([]byte, error) {
	objects, err := s.stableObjects()
	if err != nil {
		return nil, err
	}
	commands := []any{map[string]any{"destroy": map[string]any{"table": map[string]string{"family": "inet", "name": "duckos"}}}}
	for _, object := range objects {
		commands = append(commands, map[string]any{"add": object})
	}
	return json.Marshal(map[string]any{"nftables": commands})
}

// DeleteBatch emits nft delete commands for every object in the snapshot
// without destroying the surrounding table. It is the recovery surface
// the Safe Apply rollback path uses to remove the duckos_apply_guard
// chain once the host kernel has been restored — destroying the whole
// table would also wipe any filter rules the operator added out-of-band
// between the failed apply and the rollback, so a targeted delete is the
// narrowest production mechanism available.
func (s NFTSnapshot) DeleteBatch() ([]byte, error) {
	objects, err := s.stableObjects()
	if err != nil {
		return nil, err
	}
	commands := []any{}
	for _, object := range objects {
		commands = append(commands, map[string]any{"delete": object})
	}
	return json.Marshal(map[string]any{"nftables": commands})
}
