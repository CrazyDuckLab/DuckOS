// agent/modem_dbus.go: the ModemManager D-Bus secret transport.
//
// Everything the mmcli argv path had to refuse — SIM PIN/PUK unlock
// and PAP/CHAP bearer credentials — goes through the D-Bus message
// body here. Secrets are carried as method arguments and are never
// placed in argv, logs, diagnostics, or URLs; errors from the bus are
// mapped to static, secret-free reasons.
package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/godbus/dbus/v5"
)

// ModemDBus is the narrow D-Bus surface the control plane needs.
// Implementations must treat every argument carrying a secret as
// message-body data (never argv) and must not include secret bytes
// in returned errors.
type ModemDBus interface {
	// UnlockPIN sends the PIN to the SIM object
	// (org.freedesktop.ModemManager1.Sim.SendPin).
	UnlockPIN(ctx context.Context, simPath, pin string) error
	// UnlockPUK sends the PUK plus the new PIN
	// (org.freedesktop.ModemManager1.Sim.SendPuk).
	UnlockPUK(ctx context.Context, simPath, puk, newPin string) error
	// SimpleConnect activates a bearer through
	// org.freedesktop.ModemManager1.Modem.Simple.Connect with the
	// connection dict: apn, ip-type, allow-roaming and, when the
	// profile carries credentials, user/password/auth.
	SimpleConnect(ctx context.Context, modemPath, apn, ipType string, allowRoaming bool, user, password, auth string) error
}

// modemPathPatternD guards D-Bus object paths before they reach the
// bus (a caller-supplied path must be a canonical ModemManager modem
// or SIM object).
var (
	modemObjPattern  = regexp.MustCompile(`^/org/freedesktop/ModemManager1/Modem/[0-9]+$`)
	simObjPattern    = regexp.MustCompile(`^/org/freedesktop/ModemManager1/SIM/[0-9]+$`)
	pinSafePattern   = regexp.MustCompile(`^[0-9]{4,8}$`)
	pukSafePattern   = regexp.MustCompile(`^[0-9]{4,10}$`)
	dbusAuthPatterns = map[string]bool{"pap": true, "chap": true, "none": true}
)

// dbusSecretSafe bounds every interpolated secret-bearing field
// before it enters a D-Bus message (fail closed on control bytes).
var dbusSecretSafe = regexp.MustCompile(`^[\x21-\x7e]{1,128}$`)

// MMDbus speaks ModemManager1 over the system bus. Tests inject
// doubles behind ModemDBus; the production methods dial the system
// bus per call and never retain secret bytes.
type MMDbus struct{}

// UnlockPIN implements ModemDBus against the real service.
func (MMDbus) UnlockPIN(ctx context.Context, simPath, pin string) error {
	if !simObjPattern.MatchString(simPath) {
		return errors.New("cellular: sim path is not canonical")
	}
	if !pinSafePattern.MatchString(pin) {
		return errors.New("cellular: pin must be 4-8 digits")
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return errors.New("cellular: system bus is unavailable")
	}
	obj := conn.Object("org.freedesktop.ModemManager1", dbus.ObjectPath(simPath))
	if err := obj.CallWithContext(ctx, "org.freedesktop.ModemManager1.Sim.SendPin", 0, pin).Err; err != nil {
		return dbusSecretFreeError(err)
	}
	return nil
}

// UnlockPUK implements ModemDBus against the real service.
func (MMDbus) UnlockPUK(ctx context.Context, simPath, puk, newPin string) error {
	if !simObjPattern.MatchString(simPath) {
		return errors.New("cellular: sim path is not canonical")
	}
	if !pukSafePattern.MatchString(puk) || !pinSafePattern.MatchString(newPin) {
		return errors.New("cellular: puk/new pin are not canonical")
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return errors.New("cellular: system bus is unavailable")
	}
	obj := conn.Object("org.freedesktop.ModemManager1", dbus.ObjectPath(simPath))
	if err := obj.CallWithContext(ctx, "org.freedesktop.ModemManager1.Sim.SendPuk", 0, puk, newPin).Err; err != nil {
		return dbusSecretFreeError(err)
	}
	return nil
}

// SimpleConnect implements ModemDBus against the real service. The
// credentials ride the a{sv} connection dict in the message body.
func (MMDbus) SimpleConnect(ctx context.Context, modemPath, apn, ipType string, allowRoaming bool, user, password, auth string) error {
	if !modemObjPattern.MatchString(modemPath) {
		return errors.New("cellular: modem path is not canonical")
	}
	props := map[string]dbus.Variant{
		"apn":           dbus.MakeVariant(apn),
		"ip-type":       dbus.MakeVariant(ipType),
		"allow-roaming": dbus.MakeVariant(allowRoaming),
	}
	if user != "" || password != "" {
		if !dbusSecretSafe.MatchString(user) || !dbusSecretSafe.MatchString(password) {
			return errors.New("cellular: credentials contain characters outside the safe range")
		}
		if !dbusAuthPatterns[auth] {
			return errors.New("cellular: auth mode is not canonical")
		}
		props["username"] = dbus.MakeVariant(user)
		props["password"] = dbus.MakeVariant(password)
		props["auth"] = dbus.MakeVariant(auth)
	}
	conn, err := dbus.SystemBus()
	if err != nil {
		return errors.New("cellular: system bus is unavailable")
	}
	obj := conn.Object("org.freedesktop.ModemManager1", dbus.ObjectPath(modemPath))
	if err := obj.CallWithContext(ctx, "org.freedesktop.ModemManager1.Modem.Simple.Connect", 0, props).Err; err != nil {
		return dbusSecretFreeError(err)
	}
	return nil
}

// dbusSecretFreeError collapses a D-Bus error into a static,
// secret-free reason. ModemManager error names are stable identifiers
// (org.freedesktop.ModemManager1.Error.*); the message body is
// deliberately dropped so no transport echo can smuggle secrets back.
func dbusSecretFreeError(err error) error {
	var derr dbus.Error
	if errors.As(err, &derr) {
		name := derr.Name
		switch {
		case strings.Contains(name, "Sim.PinInvalid"):
			return errors.New("cellular: the SIM rejected the PIN (invalid)")
		case strings.Contains(name, "Sim.PukRequired"):
			return errors.New("cellular: the SIM requires PUK unlock first")
		case strings.Contains(name, "Sim.PinBlocked"):
			return errors.New("cellular: the SIM is PUK-blocked")
		case strings.Contains(name, "Sim"):
			return errors.New("cellular: the SIM refused the unlock attempt")
		case strings.Contains(name, "Connected"):
			return errors.New("cellular: a bearer is already connected")
		case strings.Contains(name, "NotAllowed"):
			return errors.New("cellular: ModemManager refused the operation")
		}
		return fmt.Errorf("cellular: modem operation failed (%s)", dbusClassify(name))
	}
	return errors.New("cellular: modem operation failed (transport)")
}

// dbusClassify keeps only the last identifier component of an error
// name — stable, human-readable, and derived purely from the error
// identifier, not from any message payload.
func dbusClassify(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	if name == "" {
		return "unknown"
	}
	return name
}

// compile-time interface check for the production implementation.
var _ ModemDBus = MMDbus{}
