//go:build linux

// agent/ppp_secrets_linux.go: the vault-backed writer for pppd's
// credential lookup files. Plaintext exists only inside this file's
// memory and the final 0600 write; nothing is logged, journaled or
// rendered into the artifact plan.
//
// pppd looks passwords up in /etc/ppp/chap-secrets (CHAP/MSCHAP) and
// /etc/ppp/pap-secrets (PAP) by username. DuckOS maintains a clearly
// marked managed section in each file; anything outside the section
// belongs to the host and is preserved. A file that has content but
// no markers is foreign and is refused rather than adopted.
package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CrazyDuckLab/DuckOS/internal/network"
)

const (
	pppChapPath     = "/etc/ppp/chap-secrets"
	pppPapPath      = "/etc/ppp/pap-secrets"
	pppSecretsBegin = "# --- begin duckos managed section ---"
	pppSecretsEnd   = "# --- end duckos managed section ---"
)

// PPPSecretFileWriter publishes resolved vault credentials into the
// managed section of the pppd secret files.
type PPPSecretFileWriter struct {
	Secrets VaultSecretStore
}

var _ network.PPPSecretsWriter = (*PPPSecretFileWriter)(nil)

func (w *PPPSecretFileWriter) WriteSecrets(ctx context.Context, requests []network.PPPSecretRequest) error {
	publisher := PPPSecretsPublisher{Store: w.Secrets}
	resolved, err := publisher.ResolveAll(ctx, requests)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(pppSecretsBegin + "\n")
	for user, password := range resolved {
		if strings.ContainsAny(user, "\"\n\r") {
			return fmt.Errorf("wan: username %q is not secret-file safe", user)
		}
		secret := string(password)
		if strings.ContainsAny(secret, "\n\r") {
			return errors.New("wan: stored password contains newlines")
		}
		fmt.Fprintf(&b, "%q * %q\n", user, secret)
		clear([]byte(secret))
	}
	b.WriteString(pppSecretsEnd + "\n")
	for _, path := range []string{pppChapPath, pppPapPath} {
		if err := writeManagedSecretSection(path, b.String()); err != nil {
			return err
		}
	}
	return nil
}

// writeManagedSecretSection replaces (or creates) the marked managed
// section inside one pppd secret file. Foreign content is preserved;
// unmarked foreign content refuses the write.
func writeManagedSecretSection(path, section string) error {
	var head []string
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Fresh file: the managed section is the whole content.
	case err != nil:
		return err
	default:
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		begin, end := -1, -1
		for i, l := range lines {
			switch strings.TrimSpace(l) {
			case pppSecretsBegin:
				if begin >= 0 {
					return errors.New("ppp secret file has duplicate managed-section markers")
				}
				begin = i
			case pppSecretsEnd:
				end = i
			}
		}
		if begin >= 0 && end > begin {
			head = append(head, lines[:begin]...)
			head = append(head, lines[end+1:]...)
		} else {
			// No (or broken) markers: any non-comment content is
			// foreign. Empty/comment-only files are adoptable.
			for _, l := range lines {
				t := strings.TrimSpace(l)
				if t != "" && !strings.HasPrefix(t, "#") {
					return errors.New("ppp secret file has foreign credentials; explicit operator adoption required")
				}
			}
			head = append(head, lines...)
		}
	}
	var out bytes.Buffer
	for _, l := range head {
		if strings.TrimSpace(l) != "" {
			out.WriteString(l + "\n")
		}
	}
	out.WriteString(section)
	tmp := path + ".duckos-tmp"
	if _, err := os.Lstat(tmp); !errors.Is(err, os.ErrNotExist) {
		return errors.New("ppp secret staging residue requires manual recovery")
	}
	if err := os.WriteFile(tmp, []byte(out.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
