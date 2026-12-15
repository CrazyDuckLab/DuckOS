// Package serviceunit exposes the exact shipped daemon unit for Agent ownership
// checks. The installer and compiled unit digest use one source file.
package serviceunit

import _ "embed"

//go:embed duck-dnsmasq.service
var dnsMasqUnit string

func DNSMasq() string { return dnsMasqUnit }

//go:embed duck-network-recover.service
var networkRecoveryUnit string

func NetworkRecovery() string { return networkRecoveryUnit }

//go:embed duck-hostapd.service
var hostapdUnit string

func Hostapd() string { return hostapdUnit }

//go:embed duck-route-launcher.service
var routeLauncherUnit string

//go:embed duck-link-launcher.service
var linkLauncherUnit string

func RouteLauncher() string { return routeLauncherUnit }

// LinkLauncher returns the bridge-port launcher unit.
func LinkLauncher() string { return linkLauncherUnit }

//go:embed duck-tc-launcher.service
var tcLauncherUnit string

func TCLauncher() string { return tcLauncherUnit }
