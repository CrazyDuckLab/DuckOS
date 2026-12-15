// wan_cli.go: the duck wan subcommand — staged WAN provider
// configuration and kernel observation.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
)

func wanCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("wan: missing operation (status | providers | stage | remove | apply | diagnose)")
	}
	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("wan status", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return authedCall(cf, http.MethodGet, "/api/v1/wan/status", nil, "wan status")
	case "providers":
		fs := flag.NewFlagSet("wan providers", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		return authedCall(cf, http.MethodGet, "/api/v1/wan/providers", nil, "wan providers")
	case "stage":
		fs := flag.NewFlagSet("wan stage", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		file := fs.String("file", "", "Path to a provider JSON file")
		passwordStdin := fs.Bool("password-stdin", false, "Read the PPPoE/L2TP password from stdin (never from argv or a file)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *file == "" {
			return errors.New("wan stage: --file is required")
		}
		data, err := os.ReadFile(*file)
		if err != nil {
			return fmt.Errorf("read provider file: %w", err)
		}
		var provider map[string]any
		if err := json.Unmarshal(data, &provider); err != nil {
			return fmt.Errorf("provider file is not valid JSON: %w", err)
		}
		id, _ := provider["id"].(string)
		if id == "" {
			return errors.New("wan stage: provider id is required")
		}
		body := map[string]any{"provider": provider}
		if *passwordStdin {
			password, err := readPasswordLine(os.Stdin)
			if err != nil {
				return fmt.Errorf("read password: %w", err)
			}
			if len(password) > 0 && password[len(password)-1] == '\n' {
				password = password[:len(password)-1]
			}
			if len(password) == 0 {
				return errors.New("wan stage: empty password on stdin")
			}
			body["password"] = string(password)
			for i := range password {
				password[i] = 0
			}
		}
		out, _ := json.Marshal(body)
		return authedCall(cf, http.MethodPut, "/api/v1/wan/providers/"+id, out, "wan stage")
	case "confirm", "rollback":
		return wanTxVerb(args[1:], args[0])
	case "diagnose":
		fs := flag.NewFlagSet("wan diagnose", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		id := fs.String("id", "", "Provider id to diagnose")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return errors.New("wan diagnose: --id is required")
		}
		return authedCall(cf, http.MethodGet, "/api/v1/wan/providers/"+*id+"/diagnostics", nil, "wan diagnose")
	case "remove":
		fs := flag.NewFlagSet("wan remove", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		id := fs.String("id", "", "Provider id to remove from staging")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return errors.New("wan remove: --id is required")
		}
		return authedCall(cf, http.MethodDelete, "/api/v1/wan/providers/"+*id, nil, "wan remove")
	case "apply":
		fs := flag.NewFlagSet("wan apply", flag.ContinueOnError)
		cf := addCommonFlags(fs)
		id := fs.String("id", "", "Staged provider id to apply")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return errors.New("wan apply: --id is required")
		}
		fmt.Fprintln(os.Stderr, "⚠  WAN apply mutates a live uplink through the journal-first pipeline; it rolls back automatically unless confirmed (duck network confirm --tx). 🔴 РИСК: wrong uplink changes can drop management access.")
		body, _ := json.Marshal(map[string]string{"id": *id})
		return authedCall(cf, http.MethodPost, "/api/v1/wan/apply", body, "wan apply")
	default:
		return errors.New("wan: unknown operation " + args[0])
	}
}

// readPasswordLine reads one line of secret material without ever
// echoing it into argv, a flag value or a file.
func readPasswordLine(f *os.File) ([]byte, error) {
	var out []byte
	buf := make([]byte, 1)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return out, nil
			}
			out = append(out, buf[0])
			if len(out) > 256 {
				return nil, errors.New("password exceeds 256 bytes")
			}
		}
		if err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
	}
}

func wanTxVerb(args []string, verb string) error {
	fs := flag.NewFlagSet("wan "+verb, flag.ContinueOnError)
	cf := addCommonFlags(fs)
	tx := fs.String("tx", "", "Transaction id returned by wan apply")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tx == "" {
		return errors.New("wan " + verb + ": --tx is required")
	}
	body, _ := json.Marshal(map[string]string{"transactionId": *tx})
	return authedCall(cf, http.MethodPost, "/api/v1/wan/"+verb, body, "wan "+verb)
}
