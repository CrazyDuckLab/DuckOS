// cmd/duck/recovery.go: headless disaster-recovery commands.
//
//	duck recovery export  --out FILE              fetch a signed envelope
//	duck recovery import  --file FILE             stage it on the router
//	duck recovery run     --id ID [--keys PATH]   run recovery
//	duck recovery vault-export --out FILE --master KEYFILE
//	                                              seal the vault database
//	                                              (run ON the router)
//
// The recovery commands talk to the same authenticated public API the
// web UI uses; the vault export is a local operation over the vault
// directory because the master key must never cross the network.
// Secrets are never printed: the commands print ids, counts and
// outcomes only.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/CrazyDuckLab/DuckOS/internal/vault"
)

type recoveryCommon struct {
	cf *commonFlags
}

func addRecoveryFlags(fs *flag.FlagSet) *recoveryCommon {
	return &recoveryCommon{cf: addCommonFlags(fs)}
}

// RecoveryExport fetches the newest (or named) signed envelope.
func RecoveryExport(args []string) error {
	fs := flag.NewFlagSet("recovery export", flag.ContinueOnError)
	rc := addRecoveryFlags(fs)
	out := fs.String("out", "", "output file for the envelope (required)")
	id := fs.String("id", "", "envelope id (empty = the newest)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("recovery export: --out is required")
	}
	target := "/api/v1/backup/download"
	if *id != "" {
		target += "?id=" + *id
	} else {
		// Resolve the newest id from the catalog.
		list, err := recoveryJSON(rc, http.MethodGet, "/api/v1/backup", nil)
		if err != nil {
			return err
		}
		var catalog struct {
			Backups []struct {
				ID string `json:"id"`
			} `json:"backups"`
		}
		if err := json.Unmarshal(list, &catalog); err != nil || len(catalog.Backups) == 0 {
			return errors.New("recovery export: the router has no backups on file")
		}
		target += "?id=" + catalog.Backups[0].ID
		fmt.Printf("exporting newest envelope: %s\n", catalog.Backups[0].ID)
	}
	body, err := recoveryRaw(rc, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, body, 0o600); err != nil {
		return fmt.Errorf("recovery export: write: %w", err)
	}
	fmt.Printf("envelope written: %s (%d bytes)\n", *out, len(body))
	return nil
}

// RecoveryImport stages an envelope file on the router.
func RecoveryImport(args []string) error {
	fs := flag.NewFlagSet("recovery import", flag.ContinueOnError)
	rc := addRecoveryFlags(fs)
	file := fs.String("file", "", "envelope file to stage (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" {
		return errors.New("recovery import: --file is required")
	}
	body, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("recovery import: %w", err)
	}
	resp, err := recoveryJSON(rc, http.MethodPost, "/api/v1/backup/import", body)
	if err != nil {
		return err
	}
	var staged struct {
		Status  string `json:"status"`
		ID      string `json:"id"`
		Entries int    `json:"entries"`
	}
	if err := json.Unmarshal(resp, &staged); err != nil {
		return fmt.Errorf("recovery import: unexpected response: %w", err)
	}
	fmt.Printf("staged: id=%s entries=%d\n", staged.ID, staged.Entries)
	return nil
}

// RecoveryRun drives the executor-driven recovery against the live
// roots. It never prints envelope contents.
func RecoveryRun(args []string) error {
	fs := flag.NewFlagSet("recovery run", flag.ContinueOnError)
	rc := addRecoveryFlags(fs)
	id := fs.String("id", "", "staged envelope id (required)")
	backupID := fs.String("backup-id", "headless-recovery", "durable journal label")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *id == "" {
		return errors.New("recovery run: --id is required")
	}
	payload, _ := json.Marshal(map[string]any{
		"id":         *id,
		"backupId":   *backupID,
		"backupRoot": "/var/lib/duckos-agent/backup-staging/extracted",
		"liveRoot":   "/var/lib/duckos/config",
	})
	resp, err := recoveryJSON(rc, http.MethodPost, "/api/v1/backup/recover", payload)
	if err != nil {
		return err
	}
	var result struct {
		Status  string `json:"status"`
		EntryID string `json:"entryId"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return fmt.Errorf("recovery run: unexpected response: %w", err)
	}
	if result.Status != "restored" {
		return fmt.Errorf("recovery run failed: %s", result.Error.Message)
	}
	fmt.Printf("recovery committed: journal entry %s\n", result.EntryID)
	fmt.Println("next: restart the agent, then verify with `duck doctor`")
	return nil
}

// RecoveryVaultExport seals the local vault database for out-of-band
// storage. Runs on the router (reads the master key file directly);
// the master never crosses the network and is never printed.
func RecoveryVaultExport(args []string) error {
	fs := flag.NewFlagSet("recovery vault-export", flag.ContinueOnError)
	out := fs.String("out", "", "output file for the sealed snapshot (required)")
	vaultDir := fs.String("vault-dir", "/var/lib/duckos-agent/vault", "vault directory")
	masterFile := fs.String("master-file", "/var/lib/duckos-agent/vault/master.key", "master key file (0600)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return errors.New("recovery vault-export: --out is required")
	}
	envelope, err := exportVaultDatabaseForCLI(*vaultDir, *masterFile)
	if err != nil {
		return fmt.Errorf("recovery vault-export: %w", err)
	}
	if err := os.WriteFile(*out, envelope, 0o600); err != nil {
		return fmt.Errorf("recovery vault-export: write: %w", err)
	}
	fmt.Printf("sealed vault snapshot written: %s (%d bytes)\n", *out, len(envelope))
	fmt.Println("store it with the master key file, out of band; neither travels in backups")
	return nil
}

// recoveryJSON performs an authenticated JSON round trip.
func recoveryJSON(rc *recoveryCommon, method, path string, body []byte) ([]byte, error) {
	token, err := loadToken(rc.cf.tokenFile)
	if err != nil {
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, rc.cf.endpoint+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := newClient(rc.cf.endpoint, rc.cf.tokenFile, !rc.cf.insecure)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("router API: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("router API %s %s: HTTP %d: %s", method, path, resp.StatusCode, truncateOneLine(data))
	}
	return data, nil
}

// recoveryRaw performs an authenticated request returning raw bytes.
func recoveryRaw(rc *recoveryCommon, method, path string, body []byte) ([]byte, error) {
	token, err := loadToken(rc.cf.tokenFile)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, rc.cf.endpoint+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := newClient(rc.cf.endpoint, rc.cf.tokenFile, !rc.cf.insecure)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("router API: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("router API %s %s: HTTP %d", method, path, resp.StatusCode)
	}
	return data, nil
}

func truncateOneLine(data []byte) string {
	out := make([]byte, 0, 200)
	for _, b := range data {
		if b == '\n' || b == '\r' {
			b = ' '
		}
		out = append(out, b)
		if len(out) >= 200 {
			break
		}
	}
	return string(out)
}

// exportVaultDatabaseForCLI opens the vault store with the master
// read from disk and seals the database snapshot. Master bytes stay
// in this process and are never printed or transmitted.
func exportVaultDatabaseForCLI(vaultDir, masterFile string) ([]byte, error) {
	master, err := os.ReadFile(masterFile)
	if err != nil {
		return nil, fmt.Errorf("read master key: %w", err)
	}
	store, err := vault.OpenStore(vaultDir, master)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}
	defer store.Close()
	return store.ExportDatabase()
}

// recoveryCmd dispatches the headless recovery verbs.
func recoveryCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: duck recovery [export|import|run|vault-export] [flags]")
	}
	switch args[0] {
	case "export":
		return RecoveryExport(args[1:])
	case "import":
		return RecoveryImport(args[1:])
	case "run":
		return RecoveryRun(args[1:])
	case "vault-export":
		return RecoveryVaultExport(args[1:])
	default:
		return fmt.Errorf("unknown recovery verb %q", args[0])
	}
}
