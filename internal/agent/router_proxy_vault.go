package agent

import (
	"context"
	"errors"

	"github.com/CrazyDuckLab/DuckOS/internal/xray"
)

// RouterSecretResolver narrows vault access to client credentials and trusted
// certificate material. TLS private keys and REALITY server private keys must
// never be exportable as a remote proxy's authentication field.
func (l *VaultLifecycle) RouterSecretResolver() xray.RouterSecrets {
	return func(ctx context.Context, ref xray.KeyRef, purpose string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if purpose != "xray-credential" && purpose != "tls-certificate" {
			return nil, errors.New("protected router credential unavailable")
		}
		records, err := l.List()
		if err != nil {
			return nil, errors.New("protected router credential unavailable")
		}
		for _, record := range records {
			if record.ID == ref.VaultID && record.Revision == ref.Revision && record.KeyID == ref.KeyID && record.Purpose == purpose {
				raw, err := l.Resolver().Resolve(ctx, record)
				if err != nil || len(raw) == 0 {
					return nil, errors.New("protected router credential unavailable")
				}
				return raw, nil
			}
		}
		return nil, errors.New("protected router credential unavailable")
	}
}
