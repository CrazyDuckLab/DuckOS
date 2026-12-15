/**
 * DuckOS V1 — V4 strings.
 *
 * A small, type-checked, locale-resolving string module for V4-only
 * UI. Lives outside the main typed bundle so it can grow fast and so
 * the existing Messages contract stays stable.
 *
 * Every key in this file MUST exist in every locale below. Missing
 * keys throw at module-evaluation time during development.
 */
import type { Locale } from "./messages";

// Use `any[]` for the function value type so individual callers (which
// declare more specific signatures like `(n: number) => string`) remain
// assignable without contravariance errors.
type V4Bundle = Readonly<Record<string, string | ((...args: any[]) => string)>>;
type V4Messages = Readonly<Record<Locale, V4Bundle>>;

interface V4 {
  "state.loading.title": string;
  "state.empty.title": string;
  "state.error.title": string;
  "state.degraded.title": string;
  "state.permission.title": string;
  "state.missing-contract.title": string;
  "state.stale.title": string;
  "state.unsupported.title": string;
  "state.intentionally-disabled.title": string;
  "state.loading.body": string;
  "state.empty.body": string;
  "state.error.body": string;
  "state.degraded.body": string;
  "state.permission.body": string;
  "state.missing-contract.body": string;
  "state.stale.body": string;
  "state.unsupported.body": string;
  "state.intentionally-disabled.body": string;
  "tunnels.about": string;
  "tunnels.installedCount": string;
  "tunnels.runningCount": string;
  "tunnels.services": string;
  "tunnels.none": string;
  "tunnels.interfaces": string;
  "tunnels.noLinks": string;
  "tunnels.service": string;
  "tunnels.install": string;
  "tunnels.status": string;
  "tunnels.details": string;
  "tunnels.installed": string;
  "tunnels.absent": string;
  "tunnels.running": string;
  "tunnels.stopped": string;
  "tunnels.foot": string;
  "tunnels.bad": string;
  "tunnels.badBody": string;

  "portal.safeApplyUnavailable": string;
  "routerProxy.protectDNS": string;
  "routerProxy.dnsRequired": string;
  "routerProxy.title": string;
  "routerProxy.description": string;
  "routerProxy.scopeNotice": string;
  "routerProxy.invalidFields": string;
  "routerProxy.receiptMissing": string;
  "routerProxy.readback": string;
  "routerProxy.revision": string;
  "routerProxy.savedClients": string;
  "routerProxy.runtimeActive": string;
  "routerProxy.runtimeInactive": string;
  "routerProxy.unavailable": string;
  "routerProxy.refresh": string;
  "routerProxy.udpUnavailable": string;
  "routerProxy.fallbackUnavailable": string;
  "routerProxy.pending": string;
  "routerProxy.deadline": string;
  "routerProxy.confirm": string;
  "routerProxy.rollback": string;
  "routerProxy.saved": string;
  "routerProxy.outbounds": string;
  "routerProxy.id": string;
  "routerProxy.protocol": string;
  "routerProxy.address": string;
  "routerProxy.port": string;
  "routerProxy.serverName": string;
  "routerProxy.credential": string;
  "routerProxy.caBundle": string;
  "routerProxy.credentialHint": string;
  "routerProxy.addOutbound": string;
  "routerProxy.remove": string;
  "routerProxy.clients": string;
  "routerProxy.interface": string;
  "routerProxy.sources": string;
  "routerProxy.defaultOutbound": string;
  "routerProxy.dnsResolver": string;
  "routerProxy.dnsOutbound": string;
  "routerProxy.domains": string;
  "routerProxy.destinations": string;
  "routerProxy.ruleOutbound": string;
  "routerProxy.modeFailClosed": string;
  "routerProxy.addClient": string;
  "routerProxy.disableRouting": string;
  "routerProxy.review": string;
  "routerProxy.reviewNotice": string;
  "routerProxy.apply": string;
  "routerProxy.direct": string;
  "routerProxy.block": string;
  /* Page meta */
  "pageMeta.title": string;
  "pageMeta.designOnly": string;
  "pageMeta.readOnly": string;
  "pageMeta.configurable": string;
  "pageMeta.irreversible": string;

  /* Topbar */
  "topbar.searchOpen": string;
  "topbar.openSearchHint": string;
  "topbar.openInspector": string;
  "portal.status": string;
  "portal.enabled": string;
  "portal.disabled": string;
  "portal.interface": string;
  "portal.port": string;
  "portal.ttl": string;
  "portal.page": string;
  "portal.listening": string;
  "portal.notListening": string;
  "portal.lastError": string;
  "portal.sessions": string;
  "portal.noSessions": string;
  "portal.colIp": string;
  "portal.colMac": string;
  "portal.colExpires": string;
  "portal.revoke": string;
  "portal.authorizeIp": string;
  "portal.authorize": string;
  "portal.grantedOk": string;
  "portal.actionFailed": string;
  "portal.rooms": string;
  "portal.roomsHint": string;
  "portal.noRooms": string;
  "portal.colRoom": string;
  "portal.colRoomIface": string;
  "portal.colPortal": string;
  "portal.colCheckout": string;
  "portal.checkout": string;
  "portal.addRoom": string;
  "portal.roomSaved": string;
  "portal.bound": string;
  "modem.unsupported": string;
  "modem.none": string;
  "modem.colDevice": string;
  "modem.colState": string;
  "modem.colOperator": string;
  "modem.colTech": string;
  "modem.colSignal": string;
  "modem.readonlyNote": string;
  "mon.memHistory": string;
  "mon.rxHistory": string;
  "mon.txHistory": string;
  "mon.reliability": string;
  "mon.watchdogOk": string;
  "mon.colTarget": string;
  "mon.colHealth": string;
  "mon.colRestarts": string;
  "mon.healthy": string;
  "mon.unhealthy": string;
  "mon.samplesFormat": string;
  "mon.droppedFormat": string;
  "policy.title": string;
  "policy.failClosed": string;
  "policy.failClosedHint": string;
  "policy.default": string;
  "policy.block": string;
  "policy.blockHint": string;
  "policy.fallback": string;
  "policy.fallbackHint": string;
  "policy.fallbackLeak": string;
  "policy.whereConfigured": string;
  "dash.cpuHistory": string;
  "wifi.capable": string;
  "wifi.notCapable": string;
  "wifi.planTitle": string;
  "wifi.planEmpty": string;
  "wifi.colSsid": string;
  "wifi.colBand": string;
  "wifi.colChannel": string;
  "wifi.colSecurity": string;
  "wifi.colRuntime": string;
  "wifi.colClients": string;
  "wifi.editPlan": string;
  "wifi.editTitle": string;
  "cellular.connectAdmitted": string;
  "cellular.disconnectAdmitted": string;
  "cellular.txPendingTitle": string;
  "cellular.txPendingBody": string;
  "cellular.txConfirm": string;
  "cellular.txRollback": string;
  "cellular.txConfirmed": string;
  "cellular.txRolledBack": string;
  "cellular.txControlFailed": string;
  "cellular.simPinUnlock": string;
  "cellular.simPukUnlock": string;
  "cellular.simPinPlaceholder": string;
  "cellular.simPukPlaceholder": string;
  "cellular.simNewPinPlaceholder": string;
  "cellular.simUnlockAccepted": string;
  "cellular.simUnlockRefused": string;
  "cellular.txFailed": string;
  "cellular.desiredDisconnected": string;
  "wifi.savePlan": string;
  "wifi.cancelEdit": string;
  "wifi.safeApplyUnavailable": string;
  "cellular.safeApplyUnavailable": string;
  "dnsEditor.errUpstream": string;
  "dnsEditor.errName": string;
  "dnsEditor.errAddress": string;
  "dnsEditor.errDuplicate": string;
  "dnsEditor.errTooMany": string;
  "dnsEditor.errTooManyRecords": string;
  "dnsEditor.evUpstreams": string;
  "dnsEditor.evRecords": string;
  "dnsEditor.evPolicy": string;
  "dnsEditor.upstreamsTitle": string;
  "dnsEditor.upstreamsEmpty": string;
  "dnsEditor.colUpstream": string;
  "dnsEditor.remove": string;
  "dnsEditor.addUpstream": string;
  "dnsEditor.recordsTitle": string;
  "dnsEditor.recordsEmpty": string;
  "dnsEditor.colName": string;
  "dnsEditor.colAddress": string;
  "dnsEditor.addRecord": string;
  "dnsEditor.policyTitle": string;
  "dnsEditor.policyLabel": string;
  "dnsEditor.policyOff": string;
  "dnsEditor.policyRedirect": string;
  "dnsEditor.policyHint": string;
  "dnsEditor.applied": string;
  "dnsEditor.confirmed": string;
  "dnsEditor.rolledBack": string;
  "dnsEditor.phasePending": string;
  "dnsEditor.phaseFailed": string;
  "dnsEditor.phaseApplied": string;
  "dnsEditor.phaseRolledBack": string;
  "dnsEditor.validateApply": string;
  "dnsEditor.applying": string;
  "dnsEditor.confirm": string;
  "dnsEditor.windowExpired": string;
  "dnsEditor.rollback": string;
  "dnsEditor.safeApplyHint": string;
  "dnsEditor.errNotDirty": string;
  "wifi.secretReference": string;
  "cellular.statusUnavailable": string;
  "wifi.apply": string;
  "wifi.applying": string;
  "wifi.applyOk": string;
  "wifi.applyFailed": string;
  "wifi.applyAdmitted": string;
  "wifi.colBridge": string;
  "wifi.bridgeAuto": string;
  "wifi.txPendingTitle": string;
  "wifi.txPendingBody": string;
  "wifi.txConfirm": string;
  "wifi.txRollback": string;
  "wifi.txConfirmed": string;
  "wifi.txRolledBack": string;
  "wifi.txControlFailed": string;
  "wifi.txFailed": string;
  "wifi.txPreflight": string;
  "wifi.planSaved": string;
  "wifi.planRejected": string;
  "wifi.refresh": string;
  "wifi.passHint": string;
  "cellular.unsupported": string;
  "cellular.stateLabel": string;
  "cellular.simLabel": string;
  "cellular.simMissing": string;
  "cellular.activeProfile": string;
  "cellular.noActiveProfile": string;
  "cellular.planTitle": string;
  "cellular.planEmpty": string;
  "cellular.colName": string;
  "cellular.colRoaming": string;
  "cellular.colMetered": string;
  "cellular.editPlan": string;
  "cellular.editTitle": string;
  "cellular.savePlan": string;
  "cellular.cancelEdit": string;
  "cellular.connect": string;
  "cellular.connecting": string;
  "cellular.connectOk": string;
  "cellular.connectFailed": string;
  "cellular.disconnect": string;
  "cellular.disconnecting": string;
  "cellular.disconnectOk": string;
  "cellular.disconnectFailed": string;
  "cellular.planSaved": string;
  "cellular.planRejected": string;
  "cellular.retryInfo": string;
  "cellular.retryIn": string;
  "cellular.noPinHint": string;
  "cellular.no": string;
  "cellular.yes": string;
  "mon.watchdogSafe": string;
  "mon.watchdogPersist": string;
  "dash.cpu": string;
  "dash.memory": string;
  "dash.download": string;
  "dash.upload": string;
  "dash.memHistory": string;
  "dash.uploadHistory": string;
  "dash.devicesFormat": string;
  "dash.devicesUnknown": string;
  "dash.historyEmpty": string;
  "dash.internet": string;
  "dash.lastValue": string;
  "dash.noDefaultRoute": string;
  "dash.noGateway": string;
  "dash.safeMode": string;
  "dash.safeModeHint": string;
  "dash.safeModeExit": string;
  "dash.safeModeExitConfirm": string;
  "dash.safeModeExitFailed": string;
  "dash.trafficHistory": string;
  "dash.trafficHistoryHint": string;
  "dash.trafficNow": string;
  "dash.via": string;
  "dash.wan": string;
  "nav.openMenu": string;
  "nav.closeMenu": string;
  "nav.collapseSidebar": string;
  "nav.expandSidebar": string;
  "nav.safemode": string;
  "nav.allHealthy": string;
  "nav.attention": string;
  "topbar.themeToggle": string;
  "topbar.themeLight": string;
  "topbar.themeSystem": string;
  "topbar.themeDark": string;
  "topbar.localeSelect": string;
  "topbar.endSession": string;
  "topbar.modeEasy": string;
  "topbar.modeFull": string;

  /* Shell */
  "shell.skipToMain": string;
  "shell.primaryNav": string;

  /* Rail groups */
  "rail.network": string;
  "rail.routing": string;
  "rail.security": string;
  "rail.vpn": string;
  "rail.services": string;
  "rail.system": string;
  "rail.logs": string;

  /* Easy rail */
  "easy.publish": string;
  "easy.publishSub": string;
  "easy.readCatalog": string;
  "easy.catalogError": string;
  "easy.open": string;
  "easy.gateway": string;
  "easy.uplinks": string;
  "easy.interface": string;
  "easy.address": string;
  "easy.state": string;
  "easy.networks": string;
  "easy.readNet": string;
  "easy.readInfo": string;
  "easy.noRouter": string;
  "easy.unread": string;
  "easy.full": string;
  "easy.wifiMissing": string;
  "easy.wifiInfo": string;
  "easy.noWan": string;
  "easy.wanInfo": string;
  "easy.withAddr": string;
  "easy.defaultVia": string;
  "easy.up": string;
  "easy.down": string;
  "label.Server": string;
  "label.Id": string;
  "label.State": string;
  "label.Interface": string;
  "label.Source": string;
  "label.Result": string;
  "label.Target": string;
  "label.Type": string;
  "label.Destination": string;
  "label.Severity": string;
  "label.Admin state": string;
  "label.Value": string;
  "label.Action": string;
  "label.Component": string;
  "label.Service": string;
  "label.Protocol": string;
  "label.Peer": string;
  "label.Health": string;
  "label.Size": string;
  "label.Method": string;
  "label.Status": string;
  "label.Name": string;
  "label.Priority": string;
  "label.Neighbor": string;
  "label.Port": string;
  "label.Address": string;
  "label.Zone": string;
  "label.Scope": string;
  "label.Pool": string;
  "label.Backup": string;
  "label.Host": string;
  "label.Hostname": string;
  "label.Rule": string;
  "label.Clients": string;
  "label.Message": string;
  "label.Time": string;
  "label.Direction": string;
  "label.Latency": string;
  "label.Gateway": string;
  "label.Family": string;
  "label.Table": string;
  "label.Group": string;
  "label.Class": string;
  "label.Up": string;
  "label.Down": string;
  "label.Unknown": string;
  "label.All": string;
  "label.Mode": string;
  "label.Role": string;
  "label.Subnet": string;
  "label.User": string;
  "label.Record type": string;
  "label.Policy": string;
  "label.Metric": string;
  "label.Index": string;
  "label.observed": string;
  "label.bridges": string;
  "label.warnings": string;
  "label.servers": string;
  "label.total": string;
  "label.tables": string;
  "label.rules": string;
  "label.objects": string;
  "label.findings": string;
  "label.routes": string;
  "label.interfaces": string;
  "label.uplinks": string;
  "label.backups": string;
  "label.current": string;
  "label.candidate": string;
  "label.previous": string;
  "label.last check": string;
  "label.active": string;
  "label.failed": string;
  "label.subscriptions": string;
  "label.chains": string;
  "label.protocols": string;
  "label.administratively up": string;
  "label.ipv4 addresses": string;
  "label.ipv6 addresses": string;
  "label.ipv4 subnets": string;
  "label.ipv6 subnets": string;
  "label.interfaces observed": string;
  "label.default gateway": string;
  "label.addresses": string;
  "label.available": string;
  "label.unavailable": string;
  "label.Find an interface or address": string;
  "label.Find an interface or subnet": string;
  "label.Find destination, gateway, or device": string;
  "label.All protocols": string;
  "label.All families": string;
  "label.No interfaces match this view.": string;
  "label.No subnets observed.": string;
  "label.Pagination": string;
  "label.Data table": string;
  "label.rows": string;
  "label.System clock": string;
  "label.Timezone": string;
  "label.now (UTC)": string;
  "label.synchronized": string;
  "label.active, not synchronized": string;
  "label.off": string;
  "label.Apply time configuration": string;
  "label.Timezone (e.g. Europe/Berlin)": string;
  "label.NTP enabled": string;
  "label.NTP servers": string;
  "label.NTP servers (space or comma separated, max 5)": string;
  "label.Applying…": string;
  "label.Apply configuration": string;
  "label.Time configuration applied by the agent.": string;
  "label.Refused": string;
  "label.Time changes persist across restarts. Check the time zone and NTP server names before applying.": string;
  "easy.home": string;
  "easy.internet": string;
  "easy.wifi": string;
  "easy.devices": string;
  "easy.vpn": string;
  "easy.system": string;

  /* Easy Home */
  "easyHome.title": string;
  "easyHome.subtitle": string;
  "easyHome.headlineLabel": string;
  "easyHome.statusHealthy": string;
  "easyHome.statusAttention": string;
  "easyHome.statusIncomplete": string;
  "easyHome.statusUnavailable": string;
  "easyHome.statusVerified": string;
  "easyHome.statusUnverified": string;
  "easyHome.statusInternetObserved": string;
  "easyHome.statusInternetVerified": string;
  "easyHome.statusInternetIncomplete": string;
  "easyHome.statusInternetUnavailable": string;
  "easyHome.internetCard": string;
  "easyHome.internetSub": string;
  "easyHome.internetConfigure": string;
  "easyHome.wifiCard": string;
  "easyHome.wifiSub": string;
  "easyHome.wifiConfigure": string;
  "easyHome.wifiDetails": string;
  "easyHome.devicesCard": string;
  "easyHome.devicesSub": string;
  "easyHome.devicesOpen": string;
  "easyHome.vpnCard": string;
  "easyHome.vpnSub": string;
  "easyHome.vpnConfigure": string;
  "easyHome.systemCard": string;
  "easyHome.systemSub": string;
  "easyHome.systemOpen": string;
  "easyHome.aboutTitle": string;
  "easyHome.aboutHostname": string;
  "easyHome.aboutUptime": string;
  "easyHome.aboutEnvironment": string;
  "easyHome.aboutOs": string;
  "easyHome.aboutKernel": string;
  "easyHome.aboutArchitecture": string;
  "easyHome.aboutObserved": string;
  "easyHome.details": string;
  "easyHome.unknownValue": string;

  /* Easy Care */
  "easyCare.title": string;
  "easyCare.subtitle": string;
  "easyCare.apiReachable": string;
  "easyCare.apiUnreachable": string;
  "easyCare.findingsCount": string;
  "easyCare.doctorEmptyTitle": string;
  "easyCare.doctorEmptyBody": string;
  "easyCare.doctorEmptyAction": string;
  "easyCare.doctorUnavailableTitle": string;
  "easyCare.doctorUnavailableBody": string;
  "easyCare.doctorUnavailableAction": string;
  "easyCare.findingOpenAction": string;
  "easyCare.doctorLoadingTitle": string;
  "easyCare.doctorLoadingBody": string;

  /* System Overview */
  "sys.title": string;
  "sys.subtitle": string;
  "sys.headline": string;
  "sys.headlineDescription": string;
  "sys.sectionHeadline": string;
  "sys.sectionHeadlineSub": string;
  "sys.cards": string;
  "sys.cardCpu": string;
  "sys.cardMemory": string;
  "sys.cardStorage": string;
  "sys.cardInterfaces": string;
  "sys.cardRoutes": string;
  "sys.cardUptime": string;
  "sys.cardDns": string;
  "sys.cardClock": string;
  "sys.identity": string;
  "sys.identitySub": string;
  "sys.storage": string;
  "sys.storageSub": string;
  "sys.cores": string;
  "sys.percentUsed": string;
  "sys.coresFormat": (n: number) => string;
  "sys.percentFormat": (pct: number) => string;
  "sys.observationUnknown": string;
  "sys.uptimeDaysHours": (d: number, h: number) => string;
  "sys.uptimeHours": (h: number) => string;
  "sys.uptimeMinutes": (m: number) => string;
  "sys.recentFindings": string;
  "sys.noCurrentFindings": string;
  "sys.dataStale": string;
  "sys.recentIncidents": string;
  "sys.noIncidents": string;
  "sys.loading": string;
  "sys.error": string;
  "sys.contractMissing": string;

  /* Page-specific copy */
  "pageWan.findUplink": string;
  "pageWan.defaultGateway": string;
  "pageWan.via": string;
  "pageWan.noMatch": string;
  "pageWan.noUplinks": string;
  "pageWan.failoverOrder": string;
  "pageWan.colInterface": string;
  "pageWan.colUplink": string;
  "pageWan.colState": string;
  "pageWan.colRole": string;
  "pageWan.colHealth": string;
  "pageWan.colIPv4": string;
  "pageWan.colIPv6": string;
  "pageWan.colMTU": string;

  /* Multi-WAN topology editor (P019) */
  "pageMultiwan.topology": string;
  "pageMultiwan.edit": string;
  "pageMultiwan.save": string;
  "pageMultiwan.cancel": string;
  "pageMultiwan.strategy": string;
  "pageMultiwan.primary": string;
  "pageMultiwan.intervalSeconds": string;
  "pageMultiwan.table": string;
  "pageMultiwan.selector": string;
  "pageMultiwan.members": string;
  "pageMultiwan.probes": string;
  "pageMultiwan.addMember": string;
  "pageMultiwan.addProbe": string;
  "pageMultiwan.remove": string;
  "pageMultiwan.selections": string;
  "pageMultiwan.health": string;
  "pageMultiwan.savedOk": string;
  "pageMultiwan.runtimeUnavailable": string;
  "pageMultiwan.saveFailed": string;
  "pageMultiwan.confirmReplace": string;
  "pageMultiwan.noGroups": string;
  "pageMultiwan.colMember": string;
  "pageMultiwan.colInterface": string;
  "pageMultiwan.colGateway": string;
  "pageMultiwan.colWeight": string;
  "pageMultiwan.colLoss": string;
  "pageMultiwan.colRtt": string;
  "pageMultiwan.colTarget": string;
  "pageMultiwan.colMethod": string;
  "pageMultiwan.colBoundTo": string;
  "pageMultiwan.colReason": string;
  "pageMultiwan.colSelected": string;

  /* Hardware & Capabilities (P071) */
  "pageCapabilities.title": string;
  "pageCapabilities.subtitle": string;
  "pageCapabilities.colFeature": string;
  "pageCapabilities.colState": string;
  "pageCapabilities.colDetail": string;
  "pageCapabilities.available": string;
  "pageCapabilities.unavailable": string;
  "pageCapabilities.architecture": string;
  "pageCapabilities.kernel": string;
  "pageCapabilities.ipv6": string;
  "pageCapabilities.firewallEngine": string;
  "pageCapabilities.wireless": string;
  "pageCapabilities.cellular": string;
  "pageCapabilities.storage": string;
  "pageCapabilities.binaries": string;
  "pageCapabilities.storageFree": string;
  "pageCapabilities.readonlyFs": string;
  "pageCapabilities.loadFailed": string;

  /* ActionBar */
  "actionbar.idleAllGood": string;
  "actionbar.idleQuiet": string;
  "actionbar.idleStale": string;
  "actionbar.pending": (n: number) => string;
  "actionbar.apply": string;
  "actionbar.discard": string;
  "actionbar.applying": string;
  "actionbar.confirmRequired": (s: number) => string;
  "actionbar.confirm": string;
  "actionbar.rollback": string;
  "actionbar.failed": string;
  "actionbar.failedRecovery": string;

  /* Health */
  "health.healthy": string;
  "health.needsAttention": string;
  "health.statusIncomplete": string;
  "health.observationUntrusted": string;
  "health.unavailable": string;
  "health.observationFresh": string;
  "health.observationStale": string;
  "health.observationNone": string;

  /* Search overlay */
  "search.headingPages": string;
  "search.headingObjects": string;
  "search.headingSections": string;
  "search.headingActions": string;
  "search.placeholder": string;
  "search.openHint": string;
  "search.empty": string;
  "search.emptyHint": string;
  "search.tooShort": string;
  "search.tooShortHint": string;
  "search.resultsHint": (n: number) => string;

  /* Empty states per domain */
  "empty.wireguardPeers.title": string;
  "empty.wireguardPeers.body": string;
  "empty.wireguardPeers.action": string;
  "empty.firewallRules.title": string;
  "empty.firewallRules.body": string;
  "empty.firewallRules.action": string;
  "empty.dhcpLeases.title": string;
  "empty.dhcpLeases.body": string;
  "empty.dhcpLeases.action": string;
  "empty.xray.title": string;
  "empty.xray.body": string;
  "empty.xray.action": string;
  "empty.sites.title": string;
  "empty.sites.body": string;
  "empty.sites.action": string;
  "empty.vpn.title": string;
  "empty.vpn.body": string;
  "empty.interfaces.title": string;
  "empty.interfaces.body": string;
  "empty.routes.title": string;
  "empty.routes.body": string;
  "empty.routes.action": string;
  "empty.dns.title": string;
  "empty.dns.body": string;
  "empty.dns.action": string;
  "empty.interfaces.action": string;
  "empty.services.title": string;
  "empty.services.body": string;
  "empty.generic.title": string;
  "empty.generic.body": string;
  "empty.generic.action": string;

  /* Inspector */
  "inspector.tabs.what": string;
  "inspector.tabs.why": string;
  "inspector.tabs.risk": string;
  "inspector.tabs.example": string;
  "inspector.openCTA": string;
  "inspector.technicalDetails": string;
  "inspector.noObjectSelected": string;
  "inspector.kind": string;
  "inspector.snapshot": string;
  "inspector.objectId": string;

  /* Per-domain Inspector copy. Kind matches SupportedObjectKind. */
  "inspector.domain.network.interface.what": string;
  "inspector.domain.network.interface.why": string;
  "inspector.domain.network.interface.risk": string;
  "inspector.domain.network.interface.example": string;
  "inspector.domain.network.address.what": string;
  "inspector.domain.network.address.why": string;
  "inspector.domain.network.address.risk": string;
  "inspector.domain.network.address.example": string;
  "inspector.domain.network.firewall.rule.what": string;
  "inspector.domain.network.firewall.rule.why": string;
  "inspector.domain.network.firewall.rule.risk": string;
  "inspector.domain.network.firewall.rule.example": string;
  "inspector.domain.network.firewall.set.what": string;
  "inspector.domain.network.firewall.set.why": string;
  "inspector.domain.network.firewall.set.risk": string;
  "inspector.domain.network.firewall.set.example": string;
  "inspector.domain.network.lease.what": string;
  "inspector.domain.network.lease.why": string;
  "inspector.domain.network.lease.risk": string;
  "inspector.domain.network.lease.example": string;
  "inspector.domain.wireguard.server.what": string;
  "inspector.domain.wireguard.server.why": string;
  "inspector.domain.wireguard.server.risk": string;
  "inspector.domain.wireguard.server.example": string;
  "inspector.domain.wireguard.peer.what": string;
  "inspector.domain.wireguard.peer.why": string;
  "inspector.domain.wireguard.peer.risk": string;
  "inspector.domain.wireguard.peer.example": string;
  "inspector.domain.xray.server.what": string;
  "inspector.domain.xray.server.why": string;
  "inspector.domain.xray.server.risk": string;
  "inspector.domain.xray.server.example": string;
  "inspector.domain.xray.user.what": string;
  "inspector.domain.xray.user.why": string;
  "inspector.domain.xray.user.risk": string;
  "inspector.domain.xray.user.example": string;
  "inspector.domain.dns.zone.what": string;
  "inspector.domain.dns.zone.why": string;
  "inspector.domain.dns.zone.risk": string;
  "inspector.domain.dns.zone.example": string;
  "inspector.domain.dhcp.subnet.what": string;
  "inspector.domain.dhcp.subnet.why": string;
  "inspector.domain.dhcp.subnet.risk": string;
  "inspector.domain.dhcp.subnet.example": string;
  "inspector.domain.route.map.what": string;
  "inspector.domain.route.map.why": string;
  "inspector.domain.route.map.risk": string;
  "inspector.domain.route.map.example": string;
  "inspector.domain.bgp.peer.what": string;
  "inspector.domain.bgp.peer.why": string;
  "inspector.domain.bgp.peer.risk": string;
  "inspector.domain.bgp.peer.example": string;
  "inspector.domain.ospf.area.what": string;
  "inspector.domain.ospf.area.why": string;
  "inspector.domain.ospf.area.risk": string;
  "inspector.domain.ospf.area.example": string;
  "inspector.domain.qos.class.what": string;
  "inspector.domain.qos.class.why": string;
  "inspector.domain.qos.class.risk": string;
  "inspector.domain.qos.class.example": string;
  "inspector.domain.page.network": string;
  "inspector.domain.page.wan": string;
  "inspector.domain.page.lan": string;
  "inspector.domain.page.routes": string;
  "inspector.domain.page.firewall": string;
  "inspector.domain.page.dns": string;
  "inspector.domain.page.dhcp": string;
  "inspector.domain.page.services": string;

  /* Legacy chrome strings — used by the configurator internals (filter,
     availability, actions, columns, technical details). Page chrome uses
     the v4 namespace above; this namespace exists for the lower-level
     rows, buttons and toggles still rendered by Table/FilterBar. */
  "chrome.filter": string;
  "chrome.typeToFilter": string;
  "chrome.allAvailability": string;
  "chrome.availableOnly": string;
  "chrome.nonAvailable": string;
  "chrome.availability": string;
  "chrome.create": string;
  "chrome.edit": string;
  "chrome.delete": string;
  "chrome.actions": string;
  "chrome.ofTotal": (n: number, total: number) => string;
  "chrome.technicalDetails": string;
  "chrome.collectionSnapshot": string;
  "chrome.emptyKind": string;
  "chrome.total": string;
  "chrome.active": string;
  "chrome.issues": string;

  /* V4 page chrome */
  "v4.allTechnicalColumns": string;
  "v4.hideTechnicalColumns": string;
  "v4.emptyFor": string;
  "v4.viewFull": string;
  "v4.refresh": string;
  "v4.copyAction": string;
  "v4.copied": string;
  "v4.since": string;
  "v4.units.bytes": (n: number) => string;
  "v4.units.percent": (n: number) => string;

  /* Speed Lab (P090) */
  "speedlab.title": string;
  "speedlab.subtitle": string;
  "speedlab.newProbe": string;
  "speedlab.kind": string;
  "speedlab.kindLatency": string;
  "speedlab.kindHttp": string;
  "speedlab.kindThroughput": string;
  "speedlab.host": string;
  "speedlab.port": string;
  "speedlab.url": string;
  "speedlab.duration": string;
  "speedlab.samples": string;
  "speedlab.label": string;
  "speedlab.start": string;
  "speedlab.cancel": string;
  "speedlab.state": string;
  "speedlab.stateIdle": string;
  "speedlab.stateRunning": string;
  "speedlab.stateCompleted": string;
  "speedlab.stateFailed": string;
  "speedlab.stateCancelled": string;
  "speedlab.results": string;
  "speedlab.resultSamples": string;
  "speedlab.resultMin": string;
  "speedlab.resultAvg": string;
  "speedlab.resultMax": string;
  "speedlab.resultP50": string;
  "speedlab.resultP95": string;
  "speedlab.resultP99": string;
  "speedlab.resultBytes": string;
  "speedlab.resultSeconds": string;
  "speedlab.resultBps": string;
  "speedlab.resultMbps": string;
  "speedlab.caveat": string;
  "speedlab.emptyState": string;
  "speedlab.colMetric": string;
  "speedlab.colValue": string;
  "speedlab.colCaveat": string;
  "speedlab.invalidUrl": string;
  "speedlab.hostRequired": string;
  "speedlab.portRequired": string;
  "speedlab.probeId": string;
  "speedlab.startedAt": string;
  "speedlab.finishedAt": string;
  "speedlab.notPing": string;

  /* UPnP / NAT-PMP / PCP / Wake (P065) */
  "upnp.title": string;
  "upnp.subtitle": string;
  "upnp.serviceStatus": string;
  "upnp.protocolUpnp": string;
  "upnp.protocolNatpmp": string;
  "upnp.protocolPcp": string;
  "upnp.protocolWake": string;
  "upnp.serviceOff": string;
  "upnp.serviceOn": string;
  "upnp.trustedNetworks": string;
  "upnp.activeMappings": string;
  "upnp.wakeAction": string;
  "upnp.enable": string;
  "upnp.disable": string;
  "upnp.revoke": string;
  "upnp.wake": string;
  "upnp.wakeMac": string;
  "upnp.wakeNetwork": string;
  "upnp.wakeSent": string;
  "upnp.warning": string;
  "upnp.mappingProtocol": string;
  "upnp.mappingClient": string;
  "upnp.mappingExternalPort": string;
  "upnp.mappingInternal": string;
  "upnp.mappingAge": string;
  "upnp.mappingExpires": string;
  "upnp.mappingSource": string;
  "upnp.protocolsLabel": string;
  "upnp.ttlLabel": string;
  "upnp.allowListLabel": string;
  "upnp.runtimeState": string;
  "upnp.disabledByChoice": string;
  "upnp.noMappings": string;
  "upnp.macInvalid": string;
  "upnp.sendWake": string;
  "upnp.notOnline": string;
  "upnp.listenersTitle": string;
  "upnp.listenersOff": string;
  "upnp.listenersExternal": string;
  "upnp.listenersRequests": string;
  "upnp.listenersDenied": string;
  "upnp.listenersCreated": string;
  "upnp.rejectionsTitle": string;
  "upnp.noRejections": string;
}

const en: V4Bundle = {
  "state.loading.title": "Loading",
  "state.empty.title": "Nothing here yet",
  "state.error.title": "Could not reach the system",
  "state.degraded.title": "Some components are stale",
  "state.permission.title": "Permission denied",
  "state.missing-contract.title": "API contract not implemented yet",
  "state.stale.title": "Observation is stale",
  "state.unsupported.title": "Unsupported on this platform",
  "state.intentionally-disabled.title": "Intentionally disabled",
  "state.loading.body": "Reading the system…",
  "state.empty.body": "No objects to display.",
  "state.error.body": "We could not reach the API. Check the Engine and Agent.",
  "state.degraded.body":
    "Some objects could not be observed. Values shown may be partial.",
  "state.permission.body": "Your role does not include this view.",
  "state.missing-contract.body":
    "The page exists in the V1 catalog but the public API does not yet expose the data needed to populate it. The UI stays empty on purpose — no fake success.",
  "state.stale.body":
    "We have an older snapshot, but no fresh observation has arrived within the freshness window. Values shown reflect what was last seen.",
  "state.unsupported.body":
    "This feature requires capabilities not present on this system.",
  "state.intentionally-disabled.body":
    "An operator has turned this off. It is not a fault.",
  "tunnels.about":
    "DuckOS shows third-party tunnels here. Use NetBird or Tailscale to configure, start or stop them.",
  "tunnels.installedCount": "Installed services",
  "tunnels.runningCount": "Running services",
  "tunnels.services": "Third-party services",
  "tunnels.none": "No third-party services found.",
  "tunnels.interfaces": "External WireGuard interfaces",
  "tunnels.noLinks": "No external WireGuard interfaces found.",
  "tunnels.service": "Service",
  "tunnels.install": "Installation",
  "tunnels.status": "Status",
  "tunnels.details": "Details",
  "tunnels.installed": "Installed",
  "tunnels.absent": "Not installed",
  "tunnels.running": "Running",
  "tunnels.stopped": "Not running",
  "tunnels.foot":
    "This list excludes wg0 and interfaces named wg-*. See DuckOS tunnels in the WireGuard section.",
  "tunnels.bad": "Tunnel status unavailable",
  "tunnels.badBody":
    "The system did not return valid tunnel data. Try refreshing the page.",

  "portal.safeApplyUnavailable":
    "Changing guest network settings is unavailable until commit-confirmed Safe Apply is connected.",
  "routerProxy.protectDNS":
    "Redirect LAN DNS queries to the selected DNS route and block DoT (required).",
  "routerProxy.dnsRequired":
    "Enable DNS protection before reviewing proxy policies.",
  "routerProxy.title": "Xray routing",
  "routerProxy.description":
    "Select routes for LAN clients and their DNS queries.",
  "routerProxy.scopeNotice":
    "TCP and DNS policies for selected IPv4/IPv6 clients. Unselected IPv6 traffic on these LANs is blocked. HTTPS DNS on port 443 follows ordinary traffic policy; it is not intercepted as DNS.",
  "routerProxy.invalidFields":
    "Check the required fields and use a domain rule or a destination rule.",
  "routerProxy.receiptMissing":
    "The server has not confirmed completion. Read the current state before continuing.",
  "routerProxy.readback": "Saved configuration and runtime",
  "routerProxy.revision": "Configuration revision",
  "routerProxy.savedClients": "Saved client policies",
  "routerProxy.runtimeActive":
    "Xray is running; destination reachability is not yet verified.",
  "routerProxy.runtimeInactive": "Xray is not running.",
  "routerProxy.unavailable":
    "Configuration is unavailable: the runtime or your permissions do not support this operation.",
  "routerProxy.refresh": "Refresh from server",
  "routerProxy.udpUnavailable":
    "General UDP forwarding is unavailable; only DNS UDP is supported.",
  "routerProxy.fallbackUnavailable":
    "Automatic fallback to a direct connection is unavailable.",
  "routerProxy.pending": "Waiting for confirmation",
  "routerProxy.deadline": "Time remaining",
  "routerProxy.confirm": "Confirm connection",
  "routerProxy.rollback": "Roll back",
  "routerProxy.saved": "The server confirmed and saved the change.",
  "routerProxy.outbounds": "Outbound connections",
  "routerProxy.id": "Identifier",
  "routerProxy.protocol": "Protocol",
  "routerProxy.address": "Server IP address",
  "routerProxy.port": "Port",
  "routerProxy.serverName": "TLS server name",
  "routerProxy.credential": "Credential reference",
  "routerProxy.caBundle": "Trusted CA reference (optional)",
  "routerProxy.credentialHint":
    "References use vaultId/revision/keyId. Create credentials in protected storage first. SOCKS requires a trusted private network.",
  "routerProxy.addOutbound": "Add or replace connection",
  "routerProxy.remove": "Remove",
  "routerProxy.clients": "LAN client policies",
  "routerProxy.interface": "LAN interface",
  "routerProxy.sources": "Client IP addresses or CIDRs",
  "routerProxy.defaultOutbound": "Default route",
  "routerProxy.dnsResolver": "DNS resolver IP address",
  "routerProxy.dnsOutbound": "DNS route",
  "routerProxy.domains": "Domain rule (optional)",
  "routerProxy.destinations": "Destination CIDR rule (optional)",
  "routerProxy.ruleOutbound": "Rule route",
  "routerProxy.modeFailClosed":
    "If the tunnel fails, selected traffic is blocked.",
  "routerProxy.addClient": "Add or replace client policy",
  "routerProxy.disableRouting": "Remove Xray routing configuration",
  "routerProxy.review": "Review changes",
  "routerProxy.reviewNotice":
    "The server validated this candidate. Applying starts a confirmation window; verify your connection before confirming.",
  "routerProxy.apply": "Apply with rollback protection",
  "routerProxy.direct": "Direct",
  "routerProxy.block": "Block",
  /* Page meta */
  "pageMeta.title": "Page",
  "pageMeta.designOnly": "Design-only surface",
  "pageMeta.readOnly": "Read-only",
  "pageMeta.configurable": "Configurable",
  "pageMeta.irreversible": "Irreversible",

  /* Topbar */
  "topbar.searchOpen": "Search",
  "topbar.openSearchHint": "Search pages and help",
  "topbar.openInspector": "Page help",
  "topbar.themeToggle": "Toggle theme",
  "nav.openMenu": "Open navigation",
  "dash.internet": "Internet",
  "dash.wan": "Active uplink",
  "dash.via": "via",
  "dash.noDefaultRoute": "no default route",
  "dash.noGateway": "no gateway observed",
  "dash.trafficNow": "Traffic now",
  "dash.trafficHistory": "Download history",
  "dash.cpuHistory": "CPU history",
  "mon.watchdogSafe": "Safe Mode is engaged:",
  "mon.watchdogPersist": "Watchdog state persistence problem:",
  "wifi.capable": "Wi-Fi radio present",
  "wifi.notCapable": "Wi-Fi is unavailable:",
  "wifi.planTitle": "Configured networks",
  "wifi.planEmpty": "No networks configured.",
  "wifi.colSsid": "SSID",
  "wifi.colBand": "Band",
  "wifi.colChannel": "Channel",
  "wifi.colSecurity": "Security",
  "wifi.colRuntime": "Runtime",
  "wifi.colClients": "Clients",
  "wifi.editPlan": "Edit network",
  "wifi.editTitle": "Network plan",
  "wifi.savePlan": "Save plan",
  "wifi.cancelEdit": "Cancel",
  "wifi.safeApplyUnavailable":
    "Wi-Fi activation is unavailable until protected apply and recovery are integrated. Saving a plan does not activate the radio.",
  "cellular.safeApplyUnavailable":
    "Cellular activation is unavailable until protected WAN apply and recovery are integrated. Saving a plan does not connect the modem.",
  "dnsEditor.errUpstream":
    "The resolver address must be a valid IPv4/IPv6 address (not 0.0.0.0).",
  "dnsEditor.errName":
    "The record name must be a valid hostname (a-z, 0-9, dots, dashes).",
  "dnsEditor.errAddress":
    "The record address must be a valid IPv4/IPv6 address.",
  "dnsEditor.errDuplicate": "This entry is already in the list.",
  "dnsEditor.errTooMany": "At most 16 upstreams are supported.",
  "dnsEditor.errTooManyRecords": "At most 256 local records are supported.",
  "dnsEditor.evUpstreams": "upstreams",
  "dnsEditor.evRecords": "local records",
  "dnsEditor.evPolicy": "leak protection",
  "dnsEditor.upstreamsTitle": "DNS upstreams",
  "dnsEditor.upstreamsEmpty":
    "No upstreams configured. The resolver falls back to its defaults.",
  "dnsEditor.colUpstream": "Resolver",
  "dnsEditor.remove": "Remove",
  "dnsEditor.addUpstream": "Add upstream",
  "dnsEditor.recordsTitle": "Local DNS records",
  "dnsEditor.recordsEmpty":
    "No local records. Names on the LAN resolve through upstreams.",
  "dnsEditor.colName": "Name",
  "dnsEditor.colAddress": "Address",
  "dnsEditor.addRecord": "Add record",
  "dnsEditor.policyTitle": "DNS leak protection",
  "dnsEditor.policyLabel": "Policy",
  "dnsEditor.policyOff": "Off \u2014 clients may use their own resolvers",
  "dnsEditor.policyRedirect":
    "Redirect \u2014 all LAN DNS goes through this router",
  "dnsEditor.policyHint":
    "Redirect mode force-feeds the router's resolver and blocks outbound DoT (853). Requires a managed LAN.",
  "dnsEditor.applied":
    "Changes validated and applied. Confirm inside the window to commit.",
  "dnsEditor.confirmed":
    "Configuration committed. The readback reflects the new resolver state.",
  "dnsEditor.rolledBack":
    "Rolled back. The previous resolver state is restored.",
  "dnsEditor.phasePending": "Pending confirmation",
  "dnsEditor.phaseFailed": "Apply failed",
  "dnsEditor.phaseApplied": "Applied",
  "dnsEditor.phaseRolledBack": "Rolled back",
  "dnsEditor.validateApply": "Validate & apply",
  "dnsEditor.applying": "Applying\u2026",
  "dnsEditor.confirm": "Confirm",
  "dnsEditor.windowExpired": "Window expired",
  "dnsEditor.rollback": "Roll back",
  "dnsEditor.safeApplyHint":
    "Changes go through the canonical Safe Apply workflow: validate \u2192 apply \u2192 confirm within the window, or automatic rollback.",
  "dnsEditor.errNotDirty": "No changes to apply.",
  "cellular.connectAdmitted":
    "Bearer connection applied and pending. It rolls back automatically unless confirmed",
  "cellular.disconnectAdmitted":
    "Disconnect applied and pending. Confirm to make it durable; rollback restores the bearer",
  "cellular.txPendingTitle": "Bearer transaction pending.",
  "cellular.txPendingBody":
    "The modem runs the new connection intent and rolls back automatically unless you confirm",
  "cellular.txConfirm": "Confirm",
  "cellular.txRollback": "Roll back",
  "cellular.txConfirmed": "Connection intent confirmed and committed.",
  "cellular.txRolledBack":
    "Connection intent rolled back. The previous bearer state is restored.",
  "cellular.txControlFailed":
    "The transaction is no longer pending. Refresh the state.",
  "cellular.simPinUnlock": "Unlock PIN",
  "cellular.simPukUnlock": "Unlock with PUK",
  "cellular.simPinPlaceholder": "SIM PIN",
  "cellular.simPukPlaceholder": "PUK",
  "cellular.simNewPinPlaceholder": "New PIN",
  "cellular.simUnlockAccepted": "Unlock accepted. The SIM is re-registering.",
  "cellular.simUnlockRefused": "Unlock refused.",
  "cellular.txFailed":
    "The connection change was refused before the modem moved. Nothing was applied.",
  "cellular.desiredDisconnected":
    "A committed disconnect intent keeps the bearer down; connect re-arms it.",
  "wifi.secretReference": "Wi-Fi vault reference (JSON)",
  "cellular.statusUnavailable":
    "Cellular status is unavailable. Previous observations are not current evidence.",
  "wifi.apply": "Apply to radio",
  "wifi.applying": "Applying…",
  "wifi.applyOk": "Request processed. Check the observed radio state.",
  "wifi.applyFailed": "Apply failed. Check the error and recovery state.",
  "wifi.applyAdmitted":
    "Radio change applied and pending. It rolls back automatically unless confirmed",
  "wifi.colBridge": "LAN bridge",
  "wifi.bridgeAuto": "Automatic (single LAN bridge)",
  "wifi.txPendingTitle": "Radio transaction pending.",
  "wifi.txPendingBody":
    "The access point is running the new plan and will roll back automatically unless you confirm",
  "wifi.txConfirm": "Confirm",
  "wifi.txRollback": "Roll back",
  "wifi.txConfirmed": "Radio change confirmed and committed.",
  "wifi.txRolledBack":
    "Radio change rolled back. The previous state is restored.",
  "wifi.txControlFailed":
    "The transaction is no longer pending. Refresh the state.",
  "wifi.txFailed":
    "The radio change was refused before the runtime moved. Nothing was applied.",
  "wifi.txPreflight": "Validating the radio plan against the real hardware…",
  "wifi.planSaved": "Plan saved. Apply it to the radio to take effect.",
  "wifi.planRejected": "The plan was rejected.",
  "wifi.refresh": "Refresh",
  "wifi.passHint": "Passphrases resolve from the vault at apply time.",
  "cellular.unsupported": "Cellular is unavailable:",
  "cellular.stateLabel": "Connection",
  "cellular.simLabel": "SIM",
  "cellular.simMissing": "no SIM",
  "cellular.activeProfile": "Selected profile in the plan",
  "cellular.noActiveProfile": "No active profile",
  "cellular.planTitle": "Connection profile",
  "cellular.planEmpty": "No profile configured.",
  "cellular.colName": "Name",
  "cellular.colRoaming": "Roaming",
  "cellular.colMetered": "Metered",
  "cellular.editPlan": "Edit profile",
  "cellular.editTitle": "Profile plan",
  "cellular.savePlan": "Save profile",
  "cellular.cancelEdit": "Cancel",
  "cellular.connect": "Connect",
  "cellular.connecting": "Connecting…",
  "cellular.connectOk": "Connected.",
  "cellular.connectFailed": "Connect failed",
  "cellular.disconnect": "Disconnect",
  "cellular.disconnecting": "Disconnecting…",
  "cellular.disconnectOk": "Disconnected.",
  "cellular.disconnectFailed": "Disconnect failed",
  "cellular.planSaved": "Profile saved.",
  "cellular.planRejected": "The profile was rejected.",
  "cellular.retryInfo": "Reconnect attempt",
  "cellular.retryIn": "next in",
  "cellular.noPinHint":
    "Data SIM without PIN lock. PIN/PUK unlock and APN passwords require secret arguments the agent refuses — configure them out of band.",
  "cellular.no": "No",
  "cellular.yes": "Yes",
  "dash.cpu": "CPU",
  "dash.memory": "Memory",
  "dash.download": "Download",
  "dash.upload": "Upload",
  "dash.memHistory": "Memory history",
  "dash.uploadHistory": "Upload history",
  "policy.title": "VPN failure policy",
  "policy.failClosed": "FAIL CLOSED",
  "policy.failClosedHint":
    "When the tunnel's table is empty or the tunnel is down, clients get an immediate unreachable answer. Nothing leaks to the direct uplink.",
  "policy.default": "default",
  "policy.block": "BLOCK",
  "policy.blockHint":
    "Silently blackholes the selected destinations instead of answering. Use for destinations that must never fall back.",
  "policy.fallback": "FALLBACK DIRECT",
  "policy.fallbackHint":
    "An empty table falls through to the main routing table — traffic continues outside the tunnel.",
  "policy.fallbackLeak":
    "Warning: this explicitly permits traffic outside the tunnel when it is down. A declared leak, never a silent default.",
  "policy.whereConfigured":
    "Policy rules and their failure mode are part of the network candidate and change through Safe Apply (System → Candidate and Safe Apply).",
  "portal.status": "Portal status",
  "portal.enabled": "Enabled",
  "portal.disabled": "Disabled",
  "portal.interface": "Guest interface",
  "portal.port": "Portal port",
  "portal.ttl": "Session lifetime",
  "portal.page": "Portal page",
  "portal.listening": "listening",
  "portal.notListening": "not listening",
  "portal.lastError": "Last error",
  "portal.sessions": "Guest sessions",
  "portal.noSessions": "No authorized guests.",
  "portal.colIp": "IP",
  "portal.colMac": "MAC",
  "portal.colExpires": "Expires",
  "portal.revoke": "Revoke",
  "portal.authorizeIp": "Guest IP to authorize",
  "portal.authorize": "Authorize",
  "portal.grantedOk": "Session granted.",
  "portal.actionFailed": "Action failed:",
  "portal.rooms": "Hotel rooms",
  "portal.roomsHint":
    "Presets do not create separate room networks or revoke access at checkout.",
  "portal.noRooms": "No rooms configured.",
  "portal.colRoom": "Room",
  "portal.colRoomIface": "Interface",
  "portal.colPortal": "Portal",
  "portal.colCheckout": "Checkout",
  "portal.checkout": "Remove preset",
  "portal.addRoom": "Add room",
  "portal.roomSaved": "Room saved.",
  "portal.bound": "bound",
  "modem.unsupported": "Cellular inventory is unavailable on this host.",
  "modem.none": "No modems detected.",
  "modem.colDevice": "Device",
  "modem.colState": "State",
  "modem.colOperator": "Operator",
  "modem.colTech": "Technology",
  "modem.colSignal": "Signal",
  "modem.readonlyNote":
    "Read-only inventory: the cellular connection lifecycle is not implemented yet.",
  "mon.memHistory": "Memory (MB)",
  "mon.rxHistory": "Download rate",
  "mon.txHistory": "Upload rate",
  "mon.reliability": "Reliability (watchdog)",
  "mon.watchdogOk": "watchdog active",
  "mon.colTarget": "Target",
  "mon.colHealth": "Health",
  "mon.colRestarts": "Restarts",
  "mon.healthy": "healthy",
  "mon.unhealthy": "unhealthy",
  "mon.samplesFormat": (n: number) => `${n} samples`,
  "mon.droppedFormat": (n: number) => `${n} oldest dropped`,
  "dash.historyEmpty": "no samples yet",
  "dash.devicesUnknown": "device count unavailable",
  "dash.safeMode": "Safe Mode is engaged.",
  "dash.safeModeHint":
    "Automatic restarts are suspended; recovery is operator-controlled.",
  "dash.safeModeExit": "Exit safe mode",
  "dash.safeModeExitConfirm": "Confirm: exit safe mode",
  "dash.safeModeExitFailed": "Exiting safe mode failed.",
  "dash.trafficHistoryHint": (n: number) => `${n} samples, bounded ring`,
  "dash.devicesFormat": (n: number) => `${n} DHCP devices`,
  "dash.lastValue": (v: number) => `latest ${v}%`,
  "nav.closeMenu": "Close navigation",
  "nav.collapseSidebar": "Collapse sidebar",
  "nav.expandSidebar": "Expand sidebar",
  "nav.safemode": "Safe Mode",
  "nav.allHealthy": "All systems healthy",
  "nav.attention": "Needs attention",
  "topbar.themeLight": "Light appearance",
  "topbar.themeSystem": "Follow system appearance",
  "topbar.themeDark": "Dark appearance",
  "topbar.localeSelect": "Language",
  "topbar.endSession": "End session",
  "topbar.modeEasy": "Easy",
  "topbar.modeFull": "Full",

  /* Shell */
  "shell.skipToMain": "Skip to main content",
  "shell.primaryNav": "Primary navigation",

  /* Rail groups */
  "rail.network": "Network",
  "rail.routing": "Routing",
  "rail.security": "Security",
  "rail.vpn": "VPN",
  "rail.services": "Services",
  "rail.system": "System",
  "rail.logs": "Logs & Diagnostics",

  /* Easy rail */
  "easy.publish": "Publish",
  "easy.publishSub": "View configured servers. Open a service to manage it.",
  "easy.readCatalog": "Loading servers…",
  "easy.catalogError": "Catalog unavailable",
  "easy.open": "Open",
  "easy.gateway": "Gateway",
  "easy.uplinks": "Uplinks",
  "easy.interface": "Interface",
  "easy.address": "Address",
  "easy.state": "State",
  "easy.networks": "Networks",
  "easy.readNet": "Loading network state",
  "easy.readInfo": "The router observation is still being read.",
  "easy.noRouter": "Router unavailable",
  "easy.unread": "The network status could not be read.",
  "easy.full": "Configure in Full mode",
  "easy.wifiMissing": "Wi-Fi status unavailable",
  "easy.wifiInfo": "Check network settings in Full mode.",
  "easy.noWan": "No uplinks",
  "easy.wanInfo": "Check which interface connects to the Internet.",
  "easy.withAddr": "With addresses",
  "easy.defaultVia": "Default route via",
  "easy.up": "Up",
  "easy.down": "Down",
  "label.Server": "Server",
  "label.Id": "Id",
  "label.State": "State",
  "label.Interface": "Interface",
  "label.Source": "Source",
  "label.Result": "Result",
  "label.Target": "Target",
  "label.Type": "Type",
  "label.Destination": "Destination",
  "label.Severity": "Severity",
  "label.Admin state": "Admin state",
  "label.Value": "Value",
  "label.Action": "Action",
  "label.Component": "Component",
  "label.Service": "Service",
  "label.Protocol": "Protocol",
  "label.Peer": "Peer",
  "label.Health": "Health",
  "label.Size": "Size",
  "label.Method": "Method",
  "label.Status": "Status",
  "label.Name": "Name",
  "label.Priority": "Priority",
  "label.Neighbor": "Neighbor",
  "label.Port": "Port",
  "label.Address": "Address",
  "label.Zone": "Zone",
  "label.Scope": "Scope",
  "label.Pool": "Pool",
  "label.Backup": "Backup",
  "label.Host": "Host",
  "label.Hostname": "Hostname",
  "label.Rule": "Rule",
  "label.Clients": "Clients",
  "label.Message": "Message",
  "label.Time": "Time",
  "label.Direction": "Direction",
  "label.Latency": "Latency",
  "label.Gateway": "Gateway",
  "label.Family": "Family",
  "label.Table": "Table",
  "label.Group": "Group",
  "label.Class": "Class",
  "label.Up": "Up",
  "label.Down": "Down",
  "label.Unknown": "Unknown",
  "label.All": "All",
  "label.Mode": "Mode",
  "label.Role": "Role",
  "label.Subnet": "Subnet",
  "label.User": "User",
  "label.Record type": "Record type",
  "label.Policy": "Policy",
  "label.Metric": "Metric",
  "label.Index": "Index",
  "label.observed": "observed",
  "label.bridges": "bridges",
  "label.warnings": "warnings",
  "label.servers": "servers",
  "label.total": "total",
  "label.tables": "tables",
  "label.rules": "rules",
  "label.objects": "objects",
  "label.findings": "findings",
  "label.routes": "routes",
  "label.interfaces": "interfaces",
  "label.uplinks": "uplinks",
  "label.backups": "backups",
  "label.current": "current",
  "label.candidate": "candidate",
  "label.previous": "previous",
  "label.last check": "last check",
  "label.active": "active",
  "label.failed": "failed",
  "label.subscriptions": "subscriptions",
  "label.chains": "chains",
  "label.protocols": "protocols",
  "label.administratively up": "administratively up",
  "label.ipv4 addresses": "ipv4 addresses",
  "label.ipv6 addresses": "ipv6 addresses",
  "label.ipv4 subnets": "ipv4 subnets",
  "label.ipv6 subnets": "ipv6 subnets",
  "label.interfaces observed": "interfaces observed",
  "label.default gateway": "default gateway",
  "label.addresses": "addresses",
  "label.available": "available",
  "label.unavailable": "unavailable",
  "label.Find an interface or address": "Find an interface or address",
  "label.Find an interface or subnet": "Find an interface or subnet",
  "label.Find destination, gateway, or device":
    "Find destination, gateway, or device",
  "label.All protocols": "All protocols",
  "label.All families": "All families",
  "label.No interfaces match this view.": "No interfaces match this view.",
  "label.No subnets observed.": "No subnets observed.",
  "label.Pagination": "Pagination",
  "label.Data table": "Data table",
  "label.rows": "rows",
  "label.System clock": "System clock",
  "label.Timezone": "Timezone",
  "label.now (UTC)": "now (UTC)",
  "label.synchronized": "synchronized",
  "label.active, not synchronized": "active, not synchronized",
  "label.off": "off",
  "label.Apply time configuration": "Apply time configuration",
  "label.Timezone (e.g. Europe/Berlin)": "Timezone (e.g. Europe/Berlin)",
  "label.NTP enabled": "NTP enabled",
  "label.NTP servers": "NTP servers",
  "label.NTP servers (space or comma separated, max 5)":
    "NTP servers (space or comma separated, max 5)",
  "label.Applying…": "Applying…",
  "label.Apply configuration": "Apply configuration",
  "label.Time configuration applied by the agent.":
    "Time configuration applied by the agent.",
  "label.Refused": "Refused",
  "label.Time changes persist across restarts. Check the time zone and NTP server names before applying.":
    "Time changes persist across restarts. Check the time zone and NTP server names before applying.",
  "easy.home": "Home",
  "easy.internet": "Internet",
  "easy.wifi": "Wi-Fi",
  "easy.devices": "Devices",
  "easy.vpn": "VPN",
  "easy.system": "System",

  /* Easy Home */
  "easyHome.title": "Is everything working?",
  "easyHome.subtitle":
    "A one-screen view of the network. If something is wrong, you'll see it here first.",
  "easyHome.headlineLabel": "Overall",
  "easyHome.statusHealthy": "Everything is working",
  "easyHome.statusAttention": "Some things need attention",
  "easyHome.statusIncomplete": "Status check incomplete",
  "easyHome.statusUnavailable": "Status unavailable",
  "easyHome.statusVerified": "verified",
  "easyHome.statusUnverified": "verification pending",
  "easyHome.statusInternetObserved": "Internet reachable",
  "easyHome.statusInternetVerified": "Internet reachable",
  "easyHome.statusInternetIncomplete": "Connectivity not verified",
  "easyHome.statusInternetUnavailable": "Connectivity check unavailable",
  "easyHome.internetCard": "Internet",
  "easyHome.internetSub": "How this device reaches the rest of the world.",
  "easyHome.internetConfigure": "Configure Internet",
  "easyHome.wifiCard": "Wi-Fi",
  "easyHome.wifiSub": "Wireless networks this device can reach.",
  "easyHome.wifiConfigure": "Configure Wi-Fi",
  "easyHome.wifiDetails": "Details",
  "easyHome.devicesCard": "Devices",
  "easyHome.devicesSub": "Devices currently visible on your network.",
  "easyHome.devicesOpen": "View devices",
  "easyHome.vpnCard": "VPN",
  "easyHome.vpnSub": "WireGuard and Xray services configured on this device.",
  "easyHome.vpnConfigure": "Open VPN",
  "easyHome.systemCard": "System",
  "easyHome.systemSub": "How this device is doing overall.",
  "easyHome.systemOpen": "Open Doctor",
  "easyHome.aboutTitle": "About this device",
  "easyHome.aboutHostname": "Hostname",
  "easyHome.aboutUptime": "Uptime",
  "easyHome.aboutEnvironment": "Environment",
  "easyHome.aboutOs": "Operating system",
  "easyHome.aboutKernel": "Kernel",
  "easyHome.aboutArchitecture": "Architecture",
  "easyHome.aboutObserved": "Observed",
  "easyHome.details": "Details",
  "easyHome.unknownValue": "—",

  /* Easy Care */
  "easyCare.title": "Care & recovery",
  "easyCare.subtitle":
    "What Doctor sees, and the buttons you can press to recover when something is wrong.",
  "easyCare.apiReachable": "API reachable",
  "easyCare.apiUnreachable": "API unreachable",
  "easyCare.findingsCount": "findings",
  "easyCare.doctorEmptyTitle": "No current Doctor findings",
  "easyCare.doctorEmptyBody":
    "Doctor returned an empty report. Verified system health requires additional evidence we don't have yet.",
  "easyCare.doctorEmptyAction": "Open Doctor in Full mode",
  "easyCare.doctorUnavailableTitle": "Doctor status unavailable",
  "easyCare.doctorUnavailableBody":
    "We couldn't reach Doctor. This is different from \"no findings\" — we can't confirm anything until Doctor responds.",
  "easyCare.doctorUnavailableAction": "Retry",
  "easyCare.findingOpenAction": "Open Doctor",
  "easyCare.doctorLoadingTitle": "Checking Doctor…",
  "easyCare.doctorLoadingBody":
    "Doctor hasn't responded yet. We're waiting for its first report — this is different from \"no findings\".",

  /* System Overview */
  "sys.title": "System Overview",
  "sys.subtitle": "What works, what fails, what waits to apply.",
  "sys.headline": "Overall",
  "sys.headlineDescription":
    "One top-level answer for the device, drawn from observation and the Doctor.",
  "sys.sectionHeadline": "Resources at a glance",
  "sys.sectionHeadlineSub":
    "Live signals from the system, refreshed on demand.",
  "sys.cards": "Resource cards",
  "sys.cardCpu": "CPU",
  "sys.cardMemory": "Memory",
  "sys.cardStorage": "Storage",
  "sys.cardInterfaces": "Interfaces",
  "sys.cardRoutes": "Routes",
  "sys.cardUptime": "Uptime",
  "sys.cardDns": "DNS",
  "sys.cardClock": "Clock",
  "sys.identity": "Identity",
  "sys.identitySub": "How this device presents itself.",
  "sys.storage": "Storage",
  "sys.storageSub": "Filesystems mounted on this device.",
  "sys.cores": "logical cores",
  "sys.percentUsed": "in use",
  "sys.coresFormat": (n: number) => `${n} ${n === 1 ? "core" : "cores"}`,
  "sys.observationUnknown": "Unknown — no current observation",
  "sys.percentFormat": (pct: number) => `${pct}% in use`,
  "sys.uptimeDaysHours": (d: number, h: number) =>
    `${d}d ${h}h since the last boot`,
  "sys.uptimeHours": (h: number) => `${h}h since the last boot`,
  "sys.uptimeMinutes": (m: number) => `${m}m since the last boot`,
  "sys.recentFindings": "Recent findings",
  "sys.noCurrentFindings": "No current finding details are available.",
  "sys.dataStale": "Status check is incomplete — observation may be stale.",
  "sys.recentIncidents": "Recent incidents",
  "sys.noIncidents": "No recent incidents.",
  "sys.loading": "Loading…",
  "sys.error": "Something went wrong.",
  "sys.contractMissing": "API contract not implemented.",

  "pageWan.findUplink": "Find an uplink",
  "pageWan.defaultGateway": "Default gateway:",
  "pageWan.via": "via",
  "pageWan.noMatch": "No uplinks match this view.",
  "pageWan.noUplinks": "No uplinks configured.",
  "pageWan.failoverOrder": "Failover order",
  "pageWan.colInterface": "Interface",
  "pageWan.colUplink": "Uplink",
  "pageWan.colState": "State",
  "pageWan.colRole": "Role",
  "pageWan.colHealth": "Health",
  "pageWan.colIPv4": "IPv4",
  "pageWan.colIPv6": "IPv6",
  "pageWan.colMTU": "MTU",
  "pageMultiwan.topology": "Failover topology",
  "pageMultiwan.edit": "Edit topology",
  "pageMultiwan.save": "Save topology",
  "pageMultiwan.cancel": "Cancel",
  "pageMultiwan.strategy": "Strategy",
  "pageMultiwan.primary": "Primary member",
  "pageMultiwan.intervalSeconds": "Probe interval (s)",
  "pageMultiwan.table": "Policy table",
  "pageMultiwan.selector": "Traffic selector (source CIDR)",
  "pageMultiwan.members": "Members",
  "pageMultiwan.probes": "Health probes",
  "pageMultiwan.addMember": "Add member",
  "pageMultiwan.addProbe": "Add probe",
  "pageMultiwan.remove": "Remove",
  "pageMultiwan.selections": "Current selection",
  "pageMultiwan.health": "Member health",
  "pageMultiwan.savedOk": "Topology saved and persisted.",
  "pageMultiwan.runtimeUnavailable":
    "Monitoring is available. Route changes require a qualified privileged launcher and Safe Apply; editing is unavailable in this preview.",
  "pageMultiwan.saveFailed": "Saving failed. Nothing was changed.",
  "pageMultiwan.confirmReplace":
    "Replace the whole multi-WAN topology? The previous topology is overwritten after the backend confirms.",
  "pageMultiwan.noGroups": "No failover groups are configured.",
  "pageMultiwan.colMember": "Member",
  "pageMultiwan.colInterface": "Interface",
  "pageMultiwan.colGateway": "Gateway",
  "pageMultiwan.colWeight": "Weight",
  "pageMultiwan.colTarget": "Probe target",
  "pageMultiwan.colMethod": "Method",
  "pageMultiwan.colBoundTo": "Bound to",
  "pageMultiwan.colReason": "Reason",
  "pageMultiwan.colSelected": "Selected",
  "pageMultiwan.colLoss": "Loss",
  "pageMultiwan.colRtt": "RTT",
  "pageCapabilities.title": "Hardware and Capabilities",
  "pageCapabilities.subtitle":
    "What this machine can actually do, as observed.",
  "pageCapabilities.colFeature": "Feature",
  "pageCapabilities.colState": "State",
  "pageCapabilities.colDetail": "Detail",
  "pageCapabilities.available": "Available",
  "pageCapabilities.unavailable": "Unavailable",
  "pageCapabilities.architecture": "Architecture",
  "pageCapabilities.kernel": "Kernel",
  "pageCapabilities.ipv6": "IPv6",
  "pageCapabilities.firewallEngine": "Firewall engine (nftables)",
  "pageCapabilities.wireless": "Wireless",
  "pageCapabilities.cellular": "Cellular (ModemManager)",
  "pageCapabilities.storage": "Agent state storage",
  "pageCapabilities.binaries": "Required binaries",
  "pageCapabilities.storageFree": "free",
  "pageCapabilities.readonlyFs": "read-only filesystem",
  "pageCapabilities.loadFailed": "Capabilities are not available on this host.",

  /* ActionBar */
  "actionbar.idleAllGood": "No pending changes",
  "actionbar.idleQuiet": "Quiet · nothing to apply",
  "actionbar.idleStale": "Status check incomplete · observation may be stale",
  "actionbar.pending": (n: number) =>
    `${n} ${n === 1 ? "change" : "changes"} waiting to apply`,
  "actionbar.apply": "Validate & Apply",
  "actionbar.discard": "Discard all",
  "actionbar.applying": "Applying…",
  "actionbar.confirmRequired": (s: number) =>
    `Confirmation required · auto-rollback in ${s}s`,
  "actionbar.confirm": "Confirm",
  "actionbar.rollback": "Rollback",
  "actionbar.failed": "Apply failed",
  "actionbar.failedRecovery": "Open recovery",

  /* Health */
  "health.healthy": "Healthy",
  "health.needsAttention": "Needs attention",
  "health.statusIncomplete": "Status incomplete",
  "health.observationUntrusted": "Observation may be stale",
  "health.unavailable": "Unavailable",
  "health.observationFresh": "Observation fresh",
  "health.observationStale": "Observation stale",
  "health.observationNone": "No observation",

  /* Search overlay */
  "search.headingPages": "Pages",
  "search.headingObjects": "Devices & addresses",
  "search.headingSections": "Sections",
  "search.headingActions": "Actions",
  "search.placeholder": "Search pages and help",
  "search.openHint": "Press Esc to close",
  "search.empty": "No matches for this search",
  "search.emptyHint": "Try a different name, role, or section.",
  "search.tooShort": "Keep typing",
  "search.tooShortHint": "Type at least two characters.",
  "search.resultsHint": (n: number) =>
    `${n} ${n === 1 ? "result" : "results"} · ↵ to open · ↑↓ to move`,

  /* Empty states */
  "empty.wireguardPeers.title": "No peers yet",
  "empty.wireguardPeers.body":
    "WireGuard peers let other devices join this network securely. Add a peer to issue a key and a configuration.",
  "empty.wireguardPeers.action": "Add a WireGuard peer",
  "empty.firewallRules.title": "No custom firewall rules",
  "empty.firewallRules.body":
    "Traffic follows the default policy. Add a rule to allow, reject, or block specific flows.",
  "empty.firewallRules.action": "Create a firewall rule",
  "empty.dhcpLeases.title": "No devices have requested an address yet",
  "empty.dhcpLeases.body":
    "No clients have received an address in the current observation window.",
  "empty.dhcpLeases.action": "View DHCP scopes",
  "empty.xray.title": "No Xray profiles",
  "empty.xray.body":
    "Create a profile to issue client access. Each profile describes one user and its routing rules.",
  "empty.xray.action": "Create an Xray profile",
  "empty.sites.title": "No replication sites",
  "empty.sites.body":
    "Sites connect this device to other DuckOS installations so configuration and state can travel together.",
  "empty.sites.action": "Add a site",
  "empty.vpn.title": "No VPN is configured",
  "empty.vpn.body":
    "Set up WireGuard or Xray to expose this device to a remote network or to remote clients.",
  "empty.interfaces.title": "No interfaces",
  "empty.interfaces.body":
    "No interfaces are currently visible. Check that the kernel reports at least one device.",
  "empty.routes.title": "No routes",
  "empty.routes.body":
    "Routes will appear here as soon as the kernel learns about them.",
  "empty.routes.action": "Create the first object",
  "empty.dns.title": "No DNS configuration",
  "empty.dns.body":
    "Add a resolver to tell this device where to send its DNS queries.",
  "empty.dns.action": "Add a DNS zone",
  "empty.interfaces.action": "Add an interface",
  "empty.services.title": "No services",
  "empty.services.body":
    "No services are currently listed. New services will appear after the first observation cycle.",
  "empty.generic.title": "Nothing here yet",
  "empty.generic.body":
    "This view is empty right now. Once the related feature is configured, items will appear here.",
  "empty.generic.action": "Create the first object",

  /* Inspector */
  "inspector.tabs.what": "What is this?",
  "inspector.tabs.why": "Why use it?",
  "inspector.tabs.risk": "What changes if I edit it?",
  "inspector.tabs.example": "Example",
  "inspector.openCTA": "Open page help",
  "inspector.technicalDetails": "Technical details",
  "inspector.noObjectSelected": "Select a row to see its details.",
  "inspector.kind": "Kind",
  "inspector.snapshot": "Snapshot",
  "inspector.objectId": "Object id",

  /* Per-domain Inspector copy */
  "inspector.domain.network.interface.what":
    "Interfaces are the physical and virtual network connections on this router — LAN, WAN, bridges, VLANs, tunnels.",
  "inspector.domain.network.interface.why":
    "Browse and verify the active connections. Use this to confirm a port is administratively up and to inspect the IPv4/IPv6 addresses assigned to it.",
  "inspector.domain.network.interface.risk":
    "Reading is always safe. Editing here can change which interfaces exist and may disconnect active sessions.",
  "inspector.domain.network.interface.example":
    "eth0 — the upstream WAN port — shows as administratively up with one IPv4 address and one IPv6 address assigned by the provider.",

  "inspector.domain.network.address.what":
    "An IP address is bound to a specific interface. Together with the prefix length it defines the subnet the interface participates in.",
  "inspector.domain.network.address.why":
    "Look up which interface owns a given IP, check the prefix length, and verify that an address is currently reachable.",
  "inspector.domain.network.address.risk":
    "Reading is safe. Editing here may move an address between interfaces and disrupt active sessions.",
  "inspector.domain.network.address.example":
    "192.0.2.1/24 on eth0 belongs to the LAN bridge, while 203.0.113.4/32 on eth1 is the provider-assigned WAN address.",

  "inspector.domain.network.firewall.rule.what":
    "Firewall rules determine which traffic is allowed, rejected, or dropped between networks. Rules are evaluated in order until one matches.",
  "inspector.domain.network.firewall.rule.why":
    "Use this page to add custom exceptions to the default policy — for example, to expose a service on the LAN side or to block a specific destination.",
  "inspector.domain.network.firewall.rule.risk":
    "Incorrect rules can lock you out of the router or expose services to the internet. Edits follow the Safe Apply workflow.",
  "inspector.domain.network.firewall.rule.example":
    "Allow TCP 443 from the LAN to a specific internal host so a home dashboard is reachable from your phone on Wi-Fi.",

  "inspector.domain.network.firewall.set.what":
    "Firewall sets are reusable groups of addresses, ports, or interfaces that firewall rules can reference by name.",
  "inspector.domain.network.firewall.set.why":
    "Define sets once and reference them across many rules so the policy stays readable and a single edit propagates everywhere.",
  "inspector.domain.network.firewall.set.risk":
    "Renaming or deleting a set can break any rule that references it.",
  "inspector.domain.network.firewall.set.example":
    "A set called 'guest-clients' references every address on the guest bridge so one rule can grant guest devices internet-only access.",

  "inspector.domain.network.lease.what":
    "A DHCP lease is the temporary binding between a MAC address and an IP address that the DHCP server has handed out.",
  "inspector.domain.network.lease.why":
    "See which devices received an address, when the lease expires, and which scope it came from.",
  "inspector.domain.network.lease.risk":
    "Reading is safe. Manually removing a lease forces that client to renew it on next contact.",
  "inspector.domain.network.lease.example":
    "Phone-on-wifi — 192.168.1.42 — lease valid for 12 hours from the home scope.",

  "inspector.domain.wireguard.server.what":
    "A WireGuard server is the public side of the VPN — it listens on a UDP port and accepts connections from configured peers.",
  "inspector.domain.wireguard.server.why":
    "Configure a server when you want to expose the LAN, route all client traffic through this router, or link two sites together.",
  "inspector.domain.wireguard.server.risk":
    "Incorrect listening port or key may prevent peers from connecting. Key changes invalidate every peer's configuration.",
  "inspector.domain.wireguard.server.example":
    "Server 'home-vpn' listens on UDP 51820 with a 10.66.0.0/24 tunnel and routes all peer traffic through the WAN.",

  "inspector.domain.wireguard.peer.what":
    "A WireGuard peer is one client or remote site that connects to a WireGuard server on this router.",
  "inspector.domain.wireguard.peer.why":
    "Add a peer for every device or site you want to reach the VPN. Each peer gets its own key pair and tunnel address.",
  "inspector.domain.wireguard.peer.risk":
    "Deleting a peer immediately disconnects that device from the VPN. The peer's public key cannot be recovered after deletion.",
  "inspector.domain.wireguard.peer.example":
    "Peer 'alice-laptop' connects from a phone on roaming networks and gets a fixed 10.66.0.2 tunnel address.",

  "inspector.domain.xray.server.what":
    "An Xray server is a proxy endpoint that runs on this router and forwards traffic for configured users.",
  "inspector.domain.xray.server.why":
    "Set up an Xray server when you want users to reach the internet through this router with a configured protocol and port.",
  "inspector.domain.xray.server.risk":
    "Misconfigured transport or credentials can prevent all users from connecting. The protocol choice affects compatibility with clients.",
  "inspector.domain.xray.server.example":
    "Server 'edge-1' accepts VLESS+Reality connections on TCP 443 and forwards user traffic to the WAN.",

  "inspector.domain.xray.user.what":
    "An Xray user is a credentialed client of an Xray server. Each user gets an identity (UUID), an encryption setting, and traffic limits.",
  "inspector.domain.xray.user.why":
    "Issue one user per person or device. Users receive a connection string or link to paste into their client.",
  "inspector.domain.xray.user.risk":
    "Deleting a user immediately revokes their access. Revoked users cannot be recovered unless their credential was exported first.",
  "inspector.domain.xray.user.example":
    "User 'family-phone' uses UUID-based auth with flow 'xtls-rprx-vision' and 100 GiB per month.",

  "inspector.domain.dns.zone.what":
    "A DNS zone is a slice of the namespace this router is authoritative for — for example, the local home zone.",
  "inspector.domain.dns.zone.why":
    "Inspect which zones exist, which records they contain, and which servers serve them.",
  "inspector.domain.dns.zone.risk":
    "Reading is safe. Editing zones may change how names on the LAN resolve.",
  "inspector.domain.dns.zone.example":
    "Zone 'home.lan' serves records for every device on the LAN and forwards unknown names to the upstream resolvers.",

  "inspector.domain.dhcp.subnet.what":
    "A DHCP subnet is the address pool and parameters (gateway, DNS, lease time) handed out to clients on a given network segment.",
  "inspector.domain.dhcp.subnet.why":
    "Configure one DHCP subnet per LAN segment. Each defines the range of addresses the server is allowed to lease.",
  "inspector.domain.dhcp.subnet.risk":
    "Wrong gateway or DNS values can isolate clients from the internet or from local name resolution.",
  "inspector.domain.dhcp.subnet.example":
    "Subnet 'lan-home' leases 192.168.1.100–192.168.1.250 with a 24-hour lease time and the router as both gateway and DNS.",

  "inspector.domain.route.map.what":
    "A route map matches and rewrites routing attributes — for example, to set the local preference on a prefix announced to a BGP peer.",
  "inspector.domain.route.map.why":
    "Used by BGP and policy routing. Create one when you need to control which routes are accepted, advertised, or modified.",
  "inspector.domain.route.map.risk":
    "A route map with an empty 'permit' clause can unexpectedly allow every prefix through. Always include an explicit deny or match.",
  "inspector.domain.route.map.example":
    "Map 'set-localpref-200' matches prefix-list 'customer-routes' and raises the local preference to 200 on accepted routes.",

  "inspector.domain.bgp.peer.what":
    "A BGP peer is a neighboring router with which this router exchanges routing information.",
  "inspector.domain.bgp.peer.why":
    "Configure a peer to learn routes from an upstream provider or to advertise your own prefixes.",
  "inspector.domain.bgp.peer.risk":
    "A misconfigured peer can flap or advertise unintended prefixes. Sessions must agree on ASN, hold time, and authentication.",
  "inspector.domain.bgp.peer.example":
    "Peer 'upstream-A' connects to ASN 64500 over TCP 179 with BGP MD5 authentication and advertises 203.0.113.0/24.",

  "inspector.domain.ospf.area.what":
    "An OSPF area is a logical grouping of routers and links inside an OSPF autonomous system.",
  "inspector.domain.ospf.area.why":
    "Inspect the area topology and the routers participating in each area.",
  "inspector.domain.ospf.area.risk":
    "Area misconfiguration can break intra-area routing. Read-only by default; edits require explicit confirmation.",
  "inspector.domain.ospf.area.example":
    "Area 0.0.0.0 (backbone) connects this router with the rest of the site network.",

  "inspector.domain.qos.class.what":
    "A QoS class groups traffic that should receive the same treatment — for example, voice traffic that needs low latency.",
  "inspector.domain.qos.class.why":
    "Define a class for each traffic type, then attach queueing, shaping, or policing rules to it.",
  "inspector.domain.qos.class.risk":
    "Editing a class affects every flow that matches it. A misconfigured class can starve other traffic.",
  "inspector.domain.qos.class.example":
    "Class 'voice' matches UDP 5060 and 10000–20000 and is assigned to a priority queue.",

  "inspector.domain.page.network":
    "Browse every active interface on this router. Read-only at a glance; full configuration lives in the related sub-pages.",
  "inspector.domain.page.wan":
    "Manage the upstream connection(s) to your provider. Edit only when you understand the new values — apply goes through Safe Apply.",
  "inspector.domain.page.lan":
    "Configure the local networks and the clients attached to them. Changes here may briefly disconnect Wi-Fi clients.",
  "inspector.domain.page.routes":
    "Inspect and edit the routing table and BGP sessions. Read-only at a glance; route-map edits propagate immediately.",
  "inspector.domain.page.firewall":
    "Custom firewall rules live here. The default policy still applies unless an explicit rule matches first.",
  "inspector.domain.page.dns":
    "Inspect the zones this router serves and the upstream resolvers it forwards to.",
  "inspector.domain.page.dhcp":
    "See the active leases and the configured subnets. Removing a lease forces that client to renew it on next contact.",
  "inspector.domain.page.services":
    "Read the runtime state of every subsystem — listening sockets, process health, last error. Edits follow Safe Apply.",

  /* Legacy chrome strings */
  "chrome.filter": "Filter",
  "chrome.typeToFilter": "Type to filter…",
  "chrome.allAvailability": "All",
  "chrome.availableOnly": "Available",
  "chrome.nonAvailable": "Not available",
  "chrome.availability": "Availability",
  "chrome.create": "Create",
  "chrome.edit": "Edit",
  "chrome.delete": "Delete",
  "chrome.actions": "Actions",
  "chrome.ofTotal": (n: number, total: number) => `${n} of ${total}`,
  "chrome.technicalDetails": "Technical details",
  "chrome.collectionSnapshot": "Internal snapshot",
  "chrome.emptyKind": "Nothing to show yet.",
  "chrome.total": "Total",
  "chrome.active": "Active",
  "chrome.issues": "Issues",

  /* V4 page chrome */
  "v4.allTechnicalColumns": "Show technical columns",
  "v4.hideTechnicalColumns": "Hide technical columns",
  "v4.emptyFor": "No items for this view.",
  "v4.viewFull": "View in Full mode",
  "v4.refresh": "Refresh",
  "v4.copyAction": "Copy",
  "v4.copied": "Copied",
  "v4.since": "since",
  "v4.units.bytes": (n: number) => formatBytes(n),
  "v4.units.percent": (n: number) => `${Math.round(n)}%`,

  /* Speed Lab (P090) */
  "speedlab.title": "Duck Speed Lab",
  "speedlab.subtitle":
    "Bounded latency, HTTP, and throughput probes against an allow-listed target set. Each probe is sandboxed by the Agent.",
  "speedlab.newProbe": "New probe",
  "speedlab.kind": "Probe type",
  "speedlab.kindLatency": "Latency (TCP handshake RTT)",
  "speedlab.kindHttp": "HTTP (HEAD RTT)",
  "speedlab.kindThroughput": "Throughput (HTTP GET body)",
  "speedlab.host": "Host",
  "speedlab.port": "Port",
  "speedlab.url": "URL",
  "speedlab.duration": "Duration (seconds, 1–30)",
  "speedlab.samples": "Sample limit (1–1024)",
  "speedlab.label": "Label (optional)",
  "speedlab.start": "Start",
  "speedlab.cancel": "Cancel",
  "speedlab.state": "State",
  "speedlab.stateIdle": "Idle",
  "speedlab.stateRunning": "Running",
  "speedlab.stateCompleted": "Completed",
  "speedlab.stateFailed": "Failed",
  "speedlab.stateCancelled": "Cancelled",
  "speedlab.results": "Results",
  "speedlab.resultSamples": "Samples",
  "speedlab.resultMin": "Min",
  "speedlab.resultAvg": "Average",
  "speedlab.resultMax": "Max",
  "speedlab.resultP50": "p50",
  "speedlab.resultP95": "p95",
  "speedlab.resultP99": "p99",
  "speedlab.resultBytes": "Bytes transferred",
  "speedlab.resultSeconds": "Elapsed (seconds)",
  "speedlab.resultBps": "Throughput (bytes/sec)",
  "speedlab.resultMbps": "Throughput (Mbps)",
  "speedlab.caveat":
    "This is the throughput to the configured target, not Internet bandwidth.",
  "speedlab.emptyState": "Configure a probe and press Start.",
  "speedlab.colMetric": "Metric",
  "speedlab.colValue": "Value",
  "speedlab.colCaveat": "Caveat",
  "speedlab.invalidUrl": "URL must start with http:// or https://",
  "speedlab.hostRequired": "Host is required for Latency probes",
  "speedlab.portRequired": "Port is required for Latency probes",
  "speedlab.probeId": "Probe",
  "speedlab.startedAt": "started",
  "speedlab.finishedAt": "finished",
  "speedlab.notPing": "TCP handshake RTT is not ICMP ping.",

  /* UPnP / NAT-PMP / PCP / Wake (P065) */
  "upnp.title": "Service discovery",
  "upnp.subtitle":
    "Dynamic port mapping and Wake-on-LAN, disabled by default. Only enable on a trusted LAN/VLAN.",
  "upnp.serviceStatus": "Service status",
  "upnp.protocolUpnp": "UPnP IGD",
  "upnp.protocolNatpmp": "NAT-PMP",
  "upnp.protocolPcp": "PCP",
  "upnp.protocolWake": "Wake-on-LAN",
  "upnp.serviceOff": "Disabled",
  "upnp.serviceOn": "Enabled",
  "upnp.trustedNetworks": "Trusted networks",
  "upnp.activeMappings": "Active dynamic mappings",
  "upnp.wakeAction": "Wake device",
  "upnp.enable": "Enable",
  "upnp.disable": "Disable",
  "upnp.revoke": "Revoke",
  "upnp.wake": "Wake",
  "upnp.wakeMac": "Target MAC",
  "upnp.wakeNetwork": "Network interface",
  "upnp.wakeSent": "Packet sent",
  "upnp.warning":
    "Dynamic port mapping is disabled by default and must only be enabled on trusted LANs.",
  "upnp.mappingProtocol": "Protocol",
  "upnp.mappingClient": "Client",
  "upnp.mappingExternalPort": "External port",
  "upnp.mappingInternal": "Internal destination",
  "upnp.mappingAge": "Age",
  "upnp.mappingExpires": "Expires",
  "upnp.mappingSource": "Source",
  "upnp.protocolsLabel": "Enabled protocols",
  "upnp.ttlLabel": "Mapping TTL (seconds)",
  "upnp.allowListLabel": "Allowed clients (CIDR)",
  "upnp.runtimeState": "Runtime state",
  "upnp.disabledByChoice": "Disabled by operator choice — not a failure.",
  "upnp.noMappings": "No active mappings on this network.",
  "upnp.macInvalid": "MAC must be six colon-separated hex octets.",
  "upnp.sendWake": "Send magic packet",
  "upnp.notOnline":
    "Wake only confirms packet transmission, not that the device is online.",
  "upnp.listenersTitle": "Protocol listeners",
  "upnp.listenersOff": "No protocol listeners are running.",
  "upnp.listenersExternal": "Observed external address",
  "upnp.listenersRequests": "Requests handled",
  "upnp.listenersDenied": "Requests refused",
  "upnp.listenersCreated": "Mappings created",
  "upnp.rejectionsTitle": "Rejected requests",
  "upnp.noRejections": "No refused requests recorded.",
};

const ru: V4Bundle = {
  "state.loading.title": "Загрузка",
  "state.empty.title": "Список пуст",
  "state.error.title": "Нет связи с системой",
  "state.degraded.title": "Часть данных устарела",
  "state.permission.title": "Нет доступа",
  "state.missing-contract.title": "Данные пока недоступны",
  "state.stale.title": "Данные устарели",
  "state.unsupported.title": "Функция не поддерживается",
  "state.intentionally-disabled.title": "Функция отключена",
  "state.loading.body": "Получаем данные системы…",
  "state.empty.body": "Нет записей для отображения.",
  "state.error.body": "Нет ответа от API. Проверьте службы DuckOS.",
  "state.degraded.body":
    "Не удалось получить все данные. Часть значений может отсутствовать.",
  "state.permission.body": "Ваша роль не позволяет просматривать этот раздел.",
  "state.missing-contract.body":
    "API пока не предоставляет данные для этой страницы.",
  "state.stale.body":
    "Показаны последние доступные данные. Обновлений пока нет.",
  "state.unsupported.body": "На этой системе нет необходимых компонентов.",
  "state.intentionally-disabled.body": "Оператор отключил эту функцию.",
  "tunnels.about":
    "Здесь можно проверить состояние сторонних туннелей. Настраивайте, запускайте и останавливайте их в NetBird или Tailscale.",
  "tunnels.installedCount": "Установлено служб",
  "tunnels.runningCount": "Запущено служб",
  "tunnels.services": "Сторонние службы",
  "tunnels.none": "Сторонние службы не обнаружены.",
  "tunnels.interfaces": "Сторонние интерфейсы WireGuard",
  "tunnels.noLinks": "Сторонние интерфейсы WireGuard не обнаружены.",
  "tunnels.service": "Служба",
  "tunnels.install": "Установка",
  "tunnels.status": "Состояние",
  "tunnels.details": "Сведения",
  "tunnels.installed": "Установлена",
  "tunnels.absent": "Не установлена",
  "tunnels.running": "Запущена",
  "tunnels.stopped": "Не запущена",
  "tunnels.foot":
    "В этот список не входят wg0 и интерфейсы с префиксом wg-. Туннели DuckOS показаны в разделе WireGuard.",
  "tunnels.bad": "Состояние туннелей неизвестно",
  "tunnels.badBody":
    "Система не вернула данные о туннелях. Попробуйте обновить страницу.",

  "portal.safeApplyUnavailable":
    "Изменение гостевой сети недоступно до подключения применения с подтверждением и откатом.",
  "routerProxy.protectDNS":
    "Направлять DNS-запросы LAN по выбранному маршруту и блокировать DoT (обязательно).",
  "routerProxy.dnsRequired":
    "Включите защиту DNS перед проверкой правил прокси.",
  "routerProxy.title": "Маршрутизация Xray",
  "routerProxy.description":
    "Выберите маршруты клиентов LAN и их DNS-запросов.",
  "routerProxy.scopeNotice":
    "Правила TCP и DNS для выбранных клиентов IPv4/IPv6. Остальной IPv6-трафик в этих LAN блокируется. DNS через HTTPS на порту 443 подчиняется общим правилам трафика и не перехватывается как DNS.",
  "routerProxy.invalidFields":
    "Проверьте обязательные поля. Укажите правило доменов либо адресов назначения.",
  "routerProxy.receiptMissing":
    "Сервер не подтвердил завершение. Перед продолжением прочитайте текущее состояние.",
  "routerProxy.readback": "Сохранённая конфигурация и runtime",
  "routerProxy.revision": "Ревизия конфигурации",
  "routerProxy.savedClients": "Сохранено правил клиентов",
  "routerProxy.runtimeActive":
    "Xray запущен; доступность назначения ещё не подтверждена.",
  "routerProxy.runtimeInactive": "Xray не запущен.",
  "routerProxy.unavailable":
    "Настройка недоступна: runtime или ваши права не поддерживают эту операцию.",
  "routerProxy.refresh": "Обновить с сервера",
  "routerProxy.udpUnavailable":
    "Передача произвольного UDP недоступна; поддерживается только DNS по UDP.",
  "routerProxy.fallbackUnavailable":
    "Автоматический переход на прямое соединение недоступен.",
  "routerProxy.pending": "Ожидается подтверждение",
  "routerProxy.deadline": "Осталось времени",
  "routerProxy.confirm": "Подтвердить соединение",
  "routerProxy.rollback": "Откатить",
  "routerProxy.saved": "Сервер подтвердил и сохранил изменение.",
  "routerProxy.outbounds": "Исходящие соединения",
  "routerProxy.id": "Идентификатор",
  "routerProxy.protocol": "Протокол",
  "routerProxy.address": "IP-адрес сервера",
  "routerProxy.port": "Порт",
  "routerProxy.serverName": "Имя сервера TLS",
  "routerProxy.credential": "Ссылка на учётные данные",
  "routerProxy.caBundle": "Ссылка на доверенный CA (необязательно)",
  "routerProxy.credentialHint":
    "Формат ссылки: vaultId/revision/keyId. Сначала создайте учётные данные в защищённом хранилище. SOCKS требует доверенной частной сети.",
  "routerProxy.addOutbound": "Добавить или заменить соединение",
  "routerProxy.remove": "Удалить",
  "routerProxy.clients": "Правила клиентов LAN",
  "routerProxy.interface": "Интерфейс LAN",
  "routerProxy.sources": "IP-адреса или CIDR клиентов",
  "routerProxy.defaultOutbound": "Основной маршрут",
  "routerProxy.dnsResolver": "IP-адрес DNS-сервера",
  "routerProxy.dnsOutbound": "Маршрут DNS",
  "routerProxy.domains": "Правило доменов (необязательно)",
  "routerProxy.destinations": "Правило CIDR назначения (необязательно)",
  "routerProxy.ruleOutbound": "Маршрут правила",
  "routerProxy.modeFailClosed":
    "При отказе туннеля выбранный трафик блокируется.",
  "routerProxy.addClient": "Добавить или заменить правило клиента",
  "routerProxy.disableRouting": "Удалить конфигурацию маршрутизации Xray",
  "routerProxy.review": "Проверить изменения",
  "routerProxy.reviewNotice":
    "Сервер проверил конфигурацию. После применения начнётся отсчёт до отката; проверьте соединение перед подтверждением.",
  "routerProxy.apply": "Применить с защитой откатом",
  "routerProxy.direct": "Напрямую",
  "routerProxy.block": "Блокировать",
  /* Page meta */
  "pageMeta.title": "Страница",
  "pageMeta.designOnly": "Дизайн-каркас",
  "pageMeta.readOnly": "Только чтение",
  "pageMeta.configurable": "Настраивается",
  "pageMeta.irreversible": "Необратимо",

  /* Topbar */
  "topbar.searchOpen": "Поиск",
  "topbar.openSearchHint": "Поиск страниц и справки",
  "topbar.openInspector": "Справка страницы",
  "topbar.themeToggle": "Переключить тему",
  "nav.openMenu": "Открыть навигацию",
  "dash.internet": "Интернет",
  "dash.wan": "Активный аплинк",
  "dash.via": "через",
  "dash.noDefaultRoute": "нет маршрута по умолчанию",
  "dash.noGateway": "шлюз не наблюдается",
  "dash.trafficNow": "Трафик сейчас",
  "dash.trafficHistory": "История загрузки",
  "dash.cpuHistory": "История CPU",
  "mon.watchdogSafe": "Активен Safe Mode:",
  "mon.watchdogPersist": "Проблема сохранения состояния watchdog:",
  "wifi.capable": "Радиомодуль найден",
  "wifi.notCapable": "Wi-Fi недоступен:",
  "wifi.planTitle": "Настроенные сети",
  "wifi.planEmpty": "Сети не настроены.",
  "wifi.colSsid": "SSID",
  "wifi.colBand": "Диапазон",
  "wifi.colChannel": "Канал",
  "wifi.colSecurity": "Защита",
  "wifi.colRuntime": "Состояние",
  "wifi.colClients": "Клиенты",
  "wifi.editPlan": "Изменить сеть",
  "wifi.editTitle": "План сети",
  "wifi.savePlan": "Сохранить план",
  "wifi.cancelEdit": "Отмена",
  "wifi.safeApplyUnavailable":
    "Активация Wi-Fi недоступна до подключения безопасного применения и восстановления. Сохранение плана не включает радиомодуль.",
  "cellular.safeApplyUnavailable":
    "Активация модема недоступна до подключения безопасного применения WAN и восстановления. Сохранение плана не устанавливает соединение.",
  "dnsEditor.errUpstream":
    "\u0410\u0434\u0440\u0435\u0441 \u0440\u0435\u0437\u043e\u043b\u0432\u0435\u0440\u0430 \u0434\u043e\u043b\u0436\u0435\u043d \u0431\u044b\u0442\u044c \u043a\u043e\u0440\u0440\u0435\u043a\u0442\u043d\u044b\u043c IPv4/IPv6 (\u043d\u0435 0.0.0.0).",
  "dnsEditor.errName":
    "\u0418\u043c\u044f \u0437\u0430\u043f\u0438\u0441\u0438 \u0434\u043e\u043b\u0436\u043d\u043e \u0431\u044b\u0442\u044c \u043a\u043e\u0440\u0440\u0435\u043a\u0442\u043d\u044b\u043c hostname (a-z, 0-9, \u0442\u043e\u0447\u043a\u0438, \u0434\u0435\u0444\u0438\u0441\u044b).",
  "dnsEditor.errAddress":
    "\u0410\u0434\u0440\u0435\u0441 \u0437\u0430\u043f\u0438\u0441\u0438 \u0434\u043e\u043b\u0436\u0435\u043d \u0431\u044b\u0442\u044c \u043a\u043e\u0440\u0440\u0435\u043a\u0442\u043d\u044b\u043c IPv4/IPv6.",
  "dnsEditor.errDuplicate":
    "\u0422\u0430\u043a\u0430\u044f \u0437\u0430\u043f\u0438\u0441\u044c \u0443\u0436\u0435 \u0435\u0441\u0442\u044c \u0432 \u0441\u043f\u0438\u0441\u043a\u0435.",
  "dnsEditor.errTooMany":
    "\u041f\u043e\u0434\u0434\u0435\u0440\u0436\u0438\u0432\u0430\u0435\u0442\u0441\u044f \u043d\u0435 \u0431\u043e\u043b\u0435\u0435 16 upstream-\u0441\u0435\u0440\u0432\u0435\u0440\u043e\u0432.",
  "dnsEditor.errTooManyRecords":
    "\u041f\u043e\u0434\u0434\u0435\u0440\u0436\u0438\u0432\u0430\u0435\u0442\u0441\u044f \u043d\u0435 \u0431\u043e\u043b\u0435\u0435 256 \u043b\u043e\u043a\u0430\u043b\u044c\u043d\u044b\u0445 \u0437\u0430\u043f\u0438\u0441\u0435\u0439.",
  "dnsEditor.evUpstreams":
    "upstream-\u0441\u0435\u0440\u0432\u0435\u0440\u044b",
  "dnsEditor.evRecords":
    "\u043b\u043e\u043a\u0430\u043b\u044c\u043d\u044b\u0435 \u0437\u0430\u043f\u0438\u0441\u0438",
  "dnsEditor.evPolicy":
    "\u0437\u0430\u0449\u0438\u0442\u0430 \u043e\u0442 \u0443\u0442\u0435\u0447\u0435\u043a",
  "dnsEditor.upstreamsTitle":
    "DNS upstream-\u0441\u0435\u0440\u0432\u0435\u0440\u044b",
  "dnsEditor.upstreamsEmpty":
    "Upstream-\u0441\u0435\u0440\u0432\u0435\u0440\u044b \u043d\u0435 \u0437\u0430\u0434\u0430\u043d\u044b. \u0420\u0435\u0437\u043e\u043b\u0432\u0435\u0440 \u0438\u0441\u043f\u043e\u043b\u044c\u0437\u0443\u0435\u0442 \u0437\u043d\u0430\u0447\u0435\u043d\u0438\u044f \u043f\u043e \u0443\u043c\u043e\u043b\u0447\u0430\u043d\u0438\u044e.",
  "dnsEditor.colUpstream": "\u0420\u0435\u0437\u043e\u043b\u0432\u0435\u0440",
  "dnsEditor.remove": "\u0423\u0431\u0440\u0430\u0442\u044c",
  "dnsEditor.addUpstream":
    "\u0414\u043e\u0431\u0430\u0432\u0438\u0442\u044c upstream",
  "dnsEditor.recordsTitle":
    "\u041b\u043e\u043a\u0430\u043b\u044c\u043d\u044b\u0435 DNS-\u0437\u0430\u043f\u0438\u0441\u0438",
  "dnsEditor.recordsEmpty":
    "\u041b\u043e\u043a\u0430\u043b\u044c\u043d\u044b\u0445 \u0437\u0430\u043f\u0438\u0441\u0435\u0439 \u043d\u0435\u0442. \u0418\u043c\u0435\u043d\u0430 \u0432 LAN \u0440\u0435\u0437\u043e\u043b\u0432\u044f\u0442\u0441\u044f \u0447\u0435\u0440\u0435\u0437 upstream.",
  "dnsEditor.colName": "\u0418\u043c\u044f",
  "dnsEditor.colAddress": "\u0410\u0434\u0440\u0435\u0441",
  "dnsEditor.addRecord":
    "\u0414\u043e\u0431\u0430\u0432\u0438\u0442\u044c \u0437\u0430\u043f\u0438\u0441\u044c",
  "dnsEditor.policyTitle":
    "\u0417\u0430\u0449\u0438\u0442\u0430 \u043e\u0442 DNS-\u0443\u0442\u0435\u0447\u0435\u043a",
  "dnsEditor.policyLabel": "\u041f\u043e\u043b\u0438\u0442\u0438\u043a\u0430",
  "dnsEditor.policyOff":
    "\u0412\u044b\u043a\u043b\u044e\u0447\u0435\u043d\u0430 \u2014 \u043a\u043b\u0438\u0435\u043d\u0442\u044b \u043c\u043e\u0433\u0443\u0442 \u0438\u0441\u043f\u043e\u043b\u044c\u0437\u043e\u0432\u0430\u0442\u044c \u0441\u0432\u043e\u0438 \u0440\u0435\u0437\u043e\u043b\u0432\u0435\u0440\u044b",
  "dnsEditor.policyRedirect":
    "\u041f\u0435\u0440\u0435\u043d\u0430\u043f\u0440\u0430\u0432\u043b\u0435\u043d\u0438\u0435 \u2014 \u0432\u0435\u0441\u044c DNS \u0438\u0437 LAN \u0438\u0434\u0451\u0442 \u0447\u0435\u0440\u0435\u0437 \u044d\u0442\u043e\u0442 \u0440\u043e\u0443\u0442\u0435\u0440",
  "dnsEditor.policyHint":
    "\u0420\u0435\u0436\u0438\u043c \u043f\u0435\u0440\u0435\u043d\u0430\u043f\u0440\u0430\u0432\u043b\u0435\u043d\u0438\u044f \u043f\u0440\u0438\u043d\u0443\u0434\u0438\u0442\u0435\u043b\u044c\u043d\u043e \u0437\u0430\u0432\u043e\u0434\u0438\u0442 DNS \u043a\u043b\u0438\u0435\u043d\u0442\u043e\u0432 \u043d\u0430 \u0440\u0435\u0437\u043e\u043b\u0432\u0435\u0440 \u0440\u043e\u0443\u0442\u0435\u0440\u0430 \u0438 \u0431\u043b\u043e\u043a\u0438\u0440\u0443\u0435\u0442 \u0438\u0441\u0445\u043e\u0434\u044f\u0449\u0438\u0439 DoT (853). \u0422\u0440\u0435\u0431\u0443\u0435\u0442\u0441\u044f \u0443\u043f\u0440\u0430\u0432\u043b\u044f\u0435\u043c\u044b\u0439 LAN.",
  "dnsEditor.applied":
    "\u0418\u0437\u043c\u0435\u043d\u0435\u043d\u0438\u044f \u043f\u0440\u043e\u0432\u0435\u0440\u0435\u043d\u044b \u0438 \u043f\u0440\u0438\u043c\u0435\u043d\u0435\u043d\u044b. \u041f\u043e\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u0435 \u0432 \u043f\u0440\u0435\u0434\u0435\u043b\u0430\u0445 \u043e\u043a\u043d\u0430, \u0447\u0442\u043e\u0431\u044b \u0437\u0430\u0444\u0438\u043a\u0441\u0438\u0440\u043e\u0432\u0430\u0442\u044c.",
  "dnsEditor.confirmed":
    "\u041a\u043e\u043d\u0444\u0438\u0433\u0443\u0440\u0430\u0446\u0438\u044f \u0437\u0430\u0444\u0438\u043a\u0441\u0438\u0440\u043e\u0432\u0430\u043d\u0430. \u0427\u0442\u0435\u043d\u0438\u0435 \u0441\u043e\u0441\u0442\u043e\u044f\u043d\u0438\u044f \u043e\u0442\u0440\u0430\u0436\u0430\u0435\u0442 \u043d\u043e\u0432\u044b\u0439 \u0440\u0435\u0437\u043e\u043b\u0432\u0435\u0440.",
  "dnsEditor.rolledBack":
    "\u041e\u0442\u043a\u0430\u0442 \u0432\u044b\u043f\u043e\u043b\u043d\u0435\u043d. \u0412\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d\u043e \u043f\u0440\u0435\u0434\u044b\u0434\u0443\u0449\u0435\u0435 \u0441\u043e\u0441\u0442\u043e\u044f\u043d\u0438\u0435 \u0440\u0435\u0437\u043e\u043b\u0432\u0435\u0440\u0430.",
  "dnsEditor.phasePending":
    "\u041e\u0436\u0438\u0434\u0430\u0435\u0442 \u043f\u043e\u0434\u0442\u0432\u0435\u0440\u0436\u0434\u0435\u043d\u0438\u044f",
  "dnsEditor.phaseFailed":
    "\u041f\u0440\u0438\u043c\u0435\u043d\u0435\u043d\u0438\u0435 \u043d\u0435 \u0443\u0434\u0430\u043b\u043e\u0441\u044c",
  "dnsEditor.phaseApplied":
    "\u041f\u0440\u0438\u043c\u0435\u043d\u0435\u043d\u043e",
  "dnsEditor.phaseRolledBack":
    "\u041e\u0442\u043a\u0430\u0447\u0435\u043d\u043e",
  "dnsEditor.validateApply":
    "\u041f\u0440\u043e\u0432\u0435\u0440\u0438\u0442\u044c \u0438 \u043f\u0440\u0438\u043c\u0435\u043d\u0438\u0442\u044c",
  "dnsEditor.applying":
    "\u041f\u0440\u0438\u043c\u0435\u043d\u044f\u044e\u2026",
  "dnsEditor.confirm":
    "\u041f\u043e\u0434\u0442\u0432\u0435\u0440\u0434\u0438\u0442\u044c",
  "dnsEditor.windowExpired":
    "\u041e\u043a\u043d\u043e \u0438\u0441\u0442\u0435\u043a\u043b\u043e",
  "dnsEditor.rollback": "\u041e\u0442\u043a\u0430\u0442\u0438\u0442\u044c",
  "dnsEditor.safeApplyHint":
    "\u0418\u0437\u043c\u0435\u043d\u0435\u043d\u0438\u044f \u0438\u0434\u0443\u0442 \u0447\u0435\u0440\u0435\u0437 \u043a\u0430\u043d\u043e\u043d\u0438\u0447\u0435\u0441\u043a\u0438\u0439 Safe Apply: \u043f\u0440\u043e\u0432\u0435\u0440\u043a\u0430 \u2192 \u043f\u0440\u0438\u043c\u0435\u043d\u0435\u043d\u0438\u0435 \u2192 \u043f\u043e\u0434\u0442\u0432\u0435\u0440\u0436\u0434\u0435\u043d\u0438\u0435 \u0432 \u043f\u0440\u0435\u0434\u0435\u043b\u0430\u0445 \u043e\u043a\u043d\u0430, \u0438\u043d\u0430\u0447\u0435 \u0430\u0432\u0442\u043e\u043c\u0430\u0442\u0438\u0447\u0435\u0441\u043a\u0438\u0439 \u043e\u0442\u043a\u0430\u0442.",
  "dnsEditor.errNotDirty":
    "\u041d\u0435\u0442 \u0438\u0437\u043c\u0435\u043d\u0435\u043d\u0438\u0439 \u0434\u043b\u044f \u043f\u0440\u0438\u043c\u0435\u043d\u0435\u043d\u0438\u044f.",
  "cellular.connectAdmitted":
    "Подключение применено и ожидает подтверждения. Без подтверждения откатится автоматически",
  "cellular.disconnectAdmitted":
    "Отключение применено и ожидает подтверждения. Подтвердите, чтобы сделать его постоянным; откат вернёт канал",
  "cellular.txPendingTitle": "Транзакция канала ожидает подтверждения.",
  "cellular.txPendingBody":
    "Модем работает с новым намерением соединения и откатится автоматически, если вы не подтвердите",
  "cellular.txConfirm": "Подтвердить",
  "cellular.txRollback": "Откатить",
  "cellular.txConfirmed": "Намерение соединения подтверждено и зафиксировано.",
  "cellular.txRolledBack":
    "Намерение соединения отменено. Предыдущее состояние канала восстановлено.",
  "cellular.txControlFailed":
    "Транзакция больше не ожидает подтверждения. Обновите состояние.",
  "cellular.simPinUnlock": "Разблокировать PIN",
  "cellular.simPukUnlock": "Разблокировать PUK",
  "cellular.simPinPlaceholder": "SIM PIN",
  "cellular.simPukPlaceholder": "PUK",
  "cellular.simNewPinPlaceholder": "Новый PIN",
  "cellular.simUnlockAccepted":
    "Разблокировка принята. SIM регистрируется заново.",
  "cellular.simUnlockRefused": "В разблокировке отказано.",
  "cellular.txFailed":
    "Изменение соединения отклонено до изменения модема. Ничего не применено.",
  "cellular.desiredDisconnected":
    "Зафиксированное намерение отключения держит канал выключенным; «Подключить» включит его снова.",
  "wifi.secretReference": "Ссылка на Wi-Fi-секрет в хранилище (JSON)",
  "cellular.statusUnavailable":
    "Статус модема недоступен. Предыдущие наблюдения не подтверждают текущее состояние.",
  "wifi.apply": "Применить к радио",
  "wifi.applying": "Применяю…",
  "wifi.applyOk": "Запрос обработан. Проверьте наблюдаемое состояние радио.",
  "wifi.applyFailed":
    "Применение не удалось. Проверьте ошибку и состояние восстановления.",
  "wifi.applyAdmitted":
    "Изменение радио применено и ожидает подтверждения. Без подтверждения откатится автоматически",
  "wifi.colBridge": "LAN-мост",
  "wifi.bridgeAuto": "Автоматически (единственный LAN-мост)",
  "wifi.txPendingTitle": "Транзакция радио ожидает подтверждения.",
  "wifi.txPendingBody":
    "Точка доступа работает на новом плане и откатится автоматически, если вы не подтвердите",
  "wifi.txConfirm": "Подтвердить",
  "wifi.txRollback": "Откатить",
  "wifi.txConfirmed": "Изменение радио подтверждено и зафиксировано.",
  "wifi.txRolledBack":
    "Изменение радио отменено. Предыдущее состояние восстановлено.",
  "wifi.txControlFailed":
    "Транзакция больше не ожидает подтверждения. Обновите состояние.",
  "wifi.txFailed":
    "Изменение радио отклонено до изменения среды. Ничего не применено.",
  "wifi.txPreflight": "Проверка плана радио на реальном оборудовании…",
  "wifi.planSaved": "План сохранён. Нажмите «Применить к радио».",
  "wifi.planRejected": "План отклонён.",
  "wifi.refresh": "Обновить",
  "wifi.passHint": "Пароли берутся из хранилища при применении.",
  "cellular.unsupported": "Сотовая связь недоступна:",
  "cellular.stateLabel": "Соединение",
  "cellular.simLabel": "SIM",
  "cellular.simMissing": "нет SIM",
  "cellular.activeProfile": "Выбранный профиль в плане",
  "cellular.noActiveProfile": "Профиль не выбран",
  "cellular.planTitle": "Профиль подключения",
  "cellular.planEmpty": "Профиль не настроен.",
  "cellular.colName": "Имя",
  "cellular.colRoaming": "Роуминг",
  "cellular.colMetered": "Тарифицируемый",
  "cellular.editPlan": "Изменить профиль",
  "cellular.editTitle": "Профиль",
  "cellular.savePlan": "Сохранить профиль",
  "cellular.cancelEdit": "Отмена",
  "cellular.connect": "Подключить",
  "cellular.connecting": "Подключаю…",
  "cellular.connectOk": "Подключено.",
  "cellular.connectFailed": "Не удалось подключиться",
  "cellular.disconnect": "Отключить",
  "cellular.disconnecting": "Отключаю…",
  "cellular.disconnectOk": "Отключено.",
  "cellular.disconnectFailed": "Не удалось отключить",
  "cellular.planSaved": "Профиль сохранён.",
  "cellular.planRejected": "Профиль отклонён.",
  "cellular.retryInfo": "Попытка переподключения",
  "cellular.retryIn": "следующая через",
  "cellular.noPinHint":
    "Дата-SIM без PIN. Снятие PIN/PUK и пароли APN требуют секретных аргументов, которые агент отвергает — настройте их вне системы.",
  "cellular.no": "Нет",
  "cellular.yes": "Да",
  "dash.cpu": "CPU",
  "dash.memory": "Память",
  "dash.download": "Загрузка",
  "dash.upload": "Отдача",
  "dash.memHistory": "История памяти",
  "dash.uploadHistory": "История отдачи",
  "policy.title": "Поведение при отказе VPN",
  "policy.failClosed": "FAIL CLOSED",
  "policy.failClosedHint":
    "Если таблица туннеля пуста или туннель недоступен, клиенты сразу получают unreachable. Утечки в прямой канал нет.",
  "policy.default": "по умолчанию",
  "policy.block": "BLOCK",
  "policy.blockHint":
    "Молча чернодырявит выбранные назначения вместо ответа. Для назначений, которые никогда не должны уходить в прямой канал.",
  "policy.fallback": "FALLBACK DIRECT",
  "policy.fallbackHint":
    "Пустая таблица пропускает трафик в основную таблицу — он продолжает идти вне туннеля.",
  "policy.fallbackLeak":
    "Внимание: это явно разрешает трафик вне туннеля при его отказе. Заявленная утечка, но никогда не тихое значение по умолчанию.",
  "policy.whereConfigured":
    "Policy-правила и их режим отказа — часть сетевого кандидата и меняются через Safe Apply (Система → Кандидат и Safe Apply).",
  "portal.status": "Состояние портала",
  "portal.enabled": "Включён",
  "portal.disabled": "Выключен",
  "portal.interface": "Гостевой интерфейс",
  "portal.port": "Порт портала",
  "portal.ttl": "Время жизни сессии",
  "portal.page": "Страница портала",
  "portal.listening": "слушает",
  "portal.notListening": "не слушает",
  "portal.lastError": "Последняя ошибка",
  "portal.sessions": "Гостевые сессии",
  "portal.noSessions": "Авторизованных гостей нет.",
  "portal.colIp": "IP",
  "portal.colMac": "MAC",
  "portal.colExpires": "Истекает",
  "portal.revoke": "Отозвать",
  "portal.authorizeIp": "IP гостя для авторизации",
  "portal.authorize": "Авторизовать",
  "portal.grantedOk": "Сессия выдана.",
  "portal.actionFailed": "Действие не удалось:",
  "portal.rooms": "Номера (Hotel Mode)",
  "portal.roomsHint":
    "Шаблоны не создают отдельные сети номеров и не отзывают доступ при выселении.",
  "portal.noRooms": "Номера не настроены.",
  "portal.colRoom": "Номер",
  "portal.colRoomIface": "Интерфейс",
  "portal.colPortal": "Портал",
  "portal.colCheckout": "Выезд",
  "portal.checkout": "Удалить шаблон",
  "portal.addRoom": "Добавить номер",
  "portal.roomSaved": "Номер сохранён.",
  "portal.bound": "привязан",
  "modem.unsupported": "Инвентарь сотовых модемов недоступен на этом хосте.",
  "modem.none": "Модемы не обнаружены.",
  "modem.colDevice": "Устройство",
  "modem.colState": "Состояние",
  "modem.colOperator": "Оператор",
  "modem.colTech": "Технология",
  "modem.colSignal": "Сигнал",
  "modem.readonlyNote":
    "Инвентарь только для чтения: управление подключением ещё не реализовано.",
  "mon.memHistory": "Память (МБ)",
  "mon.rxHistory": "Скорость загрузки",
  "mon.txHistory": "Скорость отдачи",
  "mon.reliability": "Надёжность (watchdog)",
  "mon.watchdogOk": "watchdog активен",
  "mon.colTarget": "Цель",
  "mon.colHealth": "Здоровье",
  "mon.colRestarts": "Перезапуски",
  "mon.healthy": "исправно",
  "mon.unhealthy": "неисправно",
  "mon.samplesFormat": (n: number) => `${n} замеров`,
  "mon.droppedFormat": (n: number) => `выброшено старых: ${n}`,
  "dash.historyEmpty": "замеров пока нет",
  "dash.devicesUnknown": "количество устройств недоступно",
  "dash.safeMode": "Включён безопасный режим.",
  "dash.safeModeHint":
    "Автоматические перезапуски приостановлены; восстановление — под контролем оператора.",
  "dash.safeModeExit": "Выйти из безопасного режима",
  "dash.safeModeExitConfirm": "Подтвердить: выйти из безопасного режима",
  "dash.safeModeExitFailed": "Не удалось выйти из безопасного режима.",
  "dash.trafficHistoryHint": (n: number) =>
    `${n} замеров (ограниченное кольцо)`,
  "dash.devicesFormat": (n: number) => `устройств по DHCP: ${n}`,
  "dash.lastValue": (v: number) => `последнее ${v}%`,
  "nav.closeMenu": "Закрыть навигацию",
  "nav.collapseSidebar": "Свернуть панель",
  "nav.expandSidebar": "Развернуть панель",
  "nav.safemode": "Безопасный режим",
  "nav.allHealthy": "Все системы в норме",
  "nav.attention": "Требует внимания",
  "topbar.themeLight": "Светлое оформление",
  "topbar.themeSystem": "Как в системе",
  "topbar.themeDark": "Тёмное оформление",
  "topbar.localeSelect": "Язык",
  "topbar.endSession": "Завершить сеанс",
  "topbar.modeEasy": "Просто",
  "topbar.modeFull": "Полный",

  /* Shell */
  "shell.skipToMain": "Перейти к содержимому",
  "shell.primaryNav": "Главная навигация",

  /* Rail groups */
  "rail.network": "Сеть",
  "rail.routing": "Маршрутизация",
  "rail.security": "Безопасность",
  "rail.vpn": "VPN",
  "rail.services": "Службы",
  "rail.system": "Система",
  "rail.logs": "Журналы и диагностика",

  /* Easy rail */
  "easy.publish": "Публикация сервисов",
  "easy.publishSub":
    "Здесь показаны настроенные серверы. Для изменения настроек откройте нужную службу.",
  "easy.readCatalog": "Загружаем список серверов…",
  "easy.catalogError": "Каталог недоступен",
  "easy.open": "Открыть",
  "easy.gateway": "Шлюз",
  "easy.uplinks": "Внешние подключения",
  "easy.interface": "Интерфейс",
  "easy.address": "Адрес",
  "easy.state": "Состояние",
  "easy.networks": "Сети",
  "easy.readNet": "Загружаем состояние сети",
  "easy.readInfo": "Получаем данные маршрутизатора.",
  "easy.noRouter": "Маршрутизатор недоступен",
  "easy.unread": "Не удалось получить состояние сети.",
  "easy.full": "Настроить в полном режиме",
  "easy.wifiMissing": "Нет данных о Wi-Fi",
  "easy.wifiInfo": "Проверьте настройки сети в полном режиме.",
  "easy.noWan": "Нет данных о внешних подключениях",
  "easy.wanInfo": "Проверьте, какой интерфейс подключён к интернету.",
  "easy.withAddr": "С адресами",
  "easy.defaultVia": "Маршрут по умолчанию через",
  "easy.up": "Активен",
  "easy.down": "Отключён",
  "label.Server": "Сервер",
  "label.Id": "ID",
  "label.State": "Состояние",
  "label.Interface": "Интерфейс",
  "label.Source": "Источник",
  "label.Result": "Результат",
  "label.Target": "Цель",
  "label.Type": "Тип",
  "label.Destination": "Назначение",
  "label.Severity": "Важность",
  "label.Admin state": "Состояние",
  "label.Value": "Значение",
  "label.Action": "Действие",
  "label.Component": "Компонент",
  "label.Service": "Служба",
  "label.Protocol": "Протокол",
  "label.Peer": "Пир",
  "label.Health": "Состояние",
  "label.Size": "Размер",
  "label.Method": "Метод",
  "label.Status": "Статус",
  "label.Name": "Имя",
  "label.Priority": "Приоритет",
  "label.Neighbor": "Сосед",
  "label.Port": "Порт",
  "label.Address": "Адрес",
  "label.Zone": "Зона",
  "label.Scope": "Область",
  "label.Pool": "Пул",
  "label.Backup": "Резервная копия",
  "label.Host": "Узел",
  "label.Hostname": "Имя узла",
  "label.Rule": "Правило",
  "label.Clients": "Клиенты",
  "label.Message": "Сообщение",
  "label.Time": "Время",
  "label.Direction": "Направление",
  "label.Latency": "Задержка",
  "label.Gateway": "Шлюз",
  "label.Family": "Версия IP",
  "label.Table": "Таблица",
  "label.Group": "Группа",
  "label.Class": "Класс",
  "label.Up": "Активен",
  "label.Down": "Отключён",
  "label.Unknown": "Неизвестно",
  "label.All": "Все",
  "label.Mode": "Режим",
  "label.Role": "Роль",
  "label.Subnet": "Подсеть",
  "label.User": "Пользователь",
  "label.Record type": "Тип записи",
  "label.Policy": "Политика",
  "label.Metric": "Метрика",
  "label.Index": "Индекс",
  "label.observed": "Время проверки",
  "label.bridges": "Мосты",
  "label.warnings": "Предупреждения",
  "label.servers": "Серверы",
  "label.total": "Всего",
  "label.tables": "Таблицы",
  "label.rules": "Правила",
  "label.objects": "Объекты",
  "label.findings": "Замечания",
  "label.routes": "Маршруты",
  "label.interfaces": "Интерфейсы",
  "label.uplinks": "Внешние подключения",
  "label.backups": "Резервные копии",
  "label.current": "Текущая версия",
  "label.candidate": "Предложено",
  "label.previous": "Предыдущая версия",
  "label.last check": "Последняя проверка",
  "label.active": "Активные",
  "label.failed": "С ошибками",
  "label.subscriptions": "Подписки",
  "label.chains": "Цепочки",
  "label.protocols": "Протоколы",
  "label.administratively up": "Включено",
  "label.ipv4 addresses": "Адреса IPv4",
  "label.ipv6 addresses": "Адреса IPv6",
  "label.ipv4 subnets": "Подсети IPv4",
  "label.ipv6 subnets": "Подсети IPv6",
  "label.interfaces observed": "Обнаружено интерфейсов",
  "label.default gateway": "Шлюз по умолчанию",
  "label.addresses": "адресов",
  "label.available": "Доступно",
  "label.unavailable": "Недоступно",
  "label.Find an interface or address": "Поиск по интерфейсу или адресу",
  "label.Find an interface or subnet": "Поиск по интерфейсу или подсети",
  "label.Find destination, gateway, or device":
    "Поиск по назначению, шлюзу или устройству",
  "label.All protocols": "Все протоколы",
  "label.All families": "Все версии IP",
  "label.No interfaces match this view.": "Подходящих интерфейсов нет.",
  "label.No subnets observed.": "Подсети не обнаружены.",
  "label.Pagination": "Страницы",
  "label.Data table": "Таблица данных",
  "label.rows": "строк",
  "label.System clock": "Системные часы",
  "label.Timezone": "Часовой пояс",
  "label.now (UTC)": "Сейчас (UTC)",
  "label.synchronized": "Синхронизировано",
  "label.active, not synchronized": "Служба работает, синхронизации нет",
  "label.off": "Отключено",
  "label.Apply time configuration": "Настройки времени",
  "label.Timezone (e.g. Europe/Berlin)": "Часовой пояс, например Europe/Moscow",
  "label.NTP enabled": "Включить NTP",
  "label.NTP servers": "Серверы NTP",
  "label.NTP servers (space or comma separated, max 5)":
    "До 5 серверов NTP через пробел или запятую",
  "label.Applying…": "Применяем…",
  "label.Apply configuration": "Применить настройки",
  "label.Time configuration applied by the agent.":
    "Настройки времени применены.",
  "label.Refused": "Отклонено",
  "label.Time changes persist across restarts. Check the time zone and NTP server names before applying.":
    "Настройки сохраняются после перезагрузки. Перед применением проверьте часовой пояс и имена серверов NTP.",
  "easy.home": "Дом",
  "easy.internet": "Интернет",
  "easy.wifi": "Wi-Fi",
  "easy.devices": "Устройства",
  "easy.vpn": "VPN",
  "easy.system": "Система",

  /* Easy Home */
  "easyHome.title": "Всё ли работает?",
  "easyHome.subtitle":
    "Однооконный обзор сети. Если что-то не так, вы увидите это здесь первым.",
  "easyHome.headlineLabel": "Общее состояние",
  "easyHome.statusHealthy": "Всё работает",
  "easyHome.statusAttention": "Некоторые вещи требуют внимания",
  "easyHome.statusIncomplete": "Проверка состояния не завершена",
  "easyHome.statusUnavailable": "Состояние недоступно",
  "easyHome.statusVerified": "проверено",
  "easyHome.statusUnverified": "проверка не завершена",
  "easyHome.statusInternetObserved": "Интернет доступен",
  "easyHome.statusInternetVerified": "Интернет доступен",
  "easyHome.statusInternetIncomplete": "Связь не проверена",
  "easyHome.statusInternetUnavailable": "Проверка связи недоступна",
  "easyHome.internetCard": "Интернет",
  "easyHome.internetSub": "Как это устройство связывается с остальным миром.",
  "easyHome.internetConfigure": "Настроить интернет",
  "easyHome.wifiCard": "Wi-Fi",
  "easyHome.wifiSub": "Беспроводные сети, доступные этому устройству.",
  "easyHome.wifiConfigure": "Настроить Wi-Fi",
  "easyHome.wifiDetails": "Подробнее",
  "easyHome.devicesCard": "Устройства",
  "easyHome.devicesSub": "Устройства, видимые в вашей сети.",
  "easyHome.devicesOpen": "Список устройств",
  "easyHome.vpnCard": "VPN",
  "easyHome.vpnSub": "WireGuard и Xray, настроенные на этом устройстве.",
  "easyHome.vpnConfigure": "Открыть VPN",
  "easyHome.systemCard": "Система",
  "easyHome.systemSub": "Общее состояние устройства.",
  "easyHome.systemOpen": "Открыть Doctor",
  "easyHome.aboutTitle": "Об этом устройстве",
  "easyHome.aboutHostname": "Имя узла",
  "easyHome.aboutUptime": "Время работы",
  "easyHome.aboutEnvironment": "Окружение",
  "easyHome.aboutOs": "Операционная система",
  "easyHome.aboutKernel": "Ядро",
  "easyHome.aboutArchitecture": "Архитектура",
  "easyHome.aboutObserved": "Наблюдалось",
  "easyHome.details": "Подробнее",
  "easyHome.unknownValue": "—",

  /* Easy Care */
  "easyCare.title": "Уход и восстановление",
  "easyCare.subtitle":
    "Что видит Doctor и какие кнопки можно нажать для восстановления, когда что-то не так.",
  "easyCare.apiReachable": "API доступен",
  "easyCare.apiUnreachable": "API недоступен",
  "easyCare.findingsCount": "замечаний",
  "easyCare.doctorEmptyTitle": "Текущих замечаний Doctor нет",
  "easyCare.doctorEmptyBody":
    "Doctor вернул пустой отчёт. Подтверждённое состояние системы требует дополнительных данных, которых у нас пока нет.",
  "easyCare.doctorEmptyAction": "Открыть Doctor в полном режиме",
  "easyCare.doctorUnavailableTitle": "Doctor недоступен",
  "easyCare.doctorUnavailableBody":
    "Мы не смогли связаться с Doctor. Это не означает «замечаний нет» — мы ничего не можем подтвердить, пока Doctor не ответит.",
  "easyCare.doctorUnavailableAction": "Повторить",
  "easyCare.findingOpenAction": "Открыть Doctor",
  "easyCare.doctorLoadingTitle": "Проверяем Doctor…",
  "easyCare.doctorLoadingBody":
    "Doctor ещё не ответил. Мы ждём первый отчёт — это не означает «замечаний нет».",

  /* System Overview */
  "sys.title": "Обзор системы",
  "sys.subtitle": "Что работает, что сбоит и что ждёт применения.",
  "sys.headline": "Общее состояние",
  "sys.headlineDescription":
    "Один верхний ответ для устройства, опирающийся на наблюдение и Doctor.",
  "sys.sectionHeadline": "Ресурсы в одной сводке",
  "sys.sectionHeadlineSub":
    "Актуальные сигналы системы, обновляются по запросу.",
  "sys.cards": "Карточки ресурсов",
  "sys.cardCpu": "ЦП",
  "sys.cardMemory": "Память",
  "sys.cardStorage": "Хранилище",
  "sys.cardInterfaces": "Интерфейсы",
  "sys.cardRoutes": "Маршруты",
  "sys.cardUptime": "Аптайм",
  "sys.cardDns": "DNS",
  "sys.cardClock": "Часы",
  "sys.identity": "Идентификация",
  "sys.identitySub": "Как это устройство представляется.",
  "sys.storage": "Хранилище",
  "sys.storageSub": "Файловые системы, смонтированные на устройстве.",
  "sys.cores": "логических ядер",
  "sys.percentUsed": "используется",
  "sys.coresFormat": (n: number) =>
    `${n} ${n === 1 ? "ядро" : n < 5 ? "ядра" : "ядер"}`,
  "sys.observationUnknown": "Неизвестно — наблюдение недоступно",
  "sys.percentFormat": (pct: number) => `${pct}% используется`,
  "sys.uptimeDaysHours": (d: number, h: number) =>
    `${d} дн ${h} ч с последней загрузки`,
  "sys.uptimeHours": (h: number) => `${h} ч с последней загрузки`,
  "sys.uptimeMinutes": (m: number) => `${m} мин с последней загрузки`,
  "sys.recentFindings": "Недавние находки",
  "sys.noCurrentFindings": "Свежих находок сейчас нет.",
  "sys.dataStale":
    "Проверка состояния не завершена — наблюдение может быть устаревшим.",
  "sys.recentIncidents": "Недавние инциденты",
  "sys.noIncidents": "Недавних инцидентов нет.",
  "sys.loading": "Загрузка…",
  "sys.error": "Что-то пошло не так.",
  "sys.contractMissing": "API-контракт не реализован.",

  "pageWan.findUplink": "Найти восходящий канал",
  "pageWan.defaultGateway": "Шлюз по умолчанию:",
  "pageWan.via": "через",
  "pageWan.noMatch": "Подходящих восходящих каналов нет.",
  "pageWan.noUplinks": "Восходящие каналы не настроены.",
  "pageWan.failoverOrder": "Порядок переключения",
  "pageWan.colInterface": "Интерфейс",
  "pageWan.colUplink": "Канал",
  "pageWan.colState": "Состояние",
  "pageWan.colRole": "Роль",
  "pageWan.colHealth": "Здоровье",
  "pageWan.colIPv4": "IPv4",
  "pageWan.colIPv6": "IPv6",
  "pageWan.colMTU": "MTU",
  "pageMultiwan.topology": "Топология отказоустойчивости",
  "pageMultiwan.edit": "Изменить топологию",
  "pageMultiwan.save": "Сохранить топологию",
  "pageMultiwan.cancel": "Отмена",
  "pageMultiwan.strategy": "Стратегия",
  "pageMultiwan.primary": "Основной член",
  "pageMultiwan.intervalSeconds": "Интервал проб (с)",
  "pageMultiwan.table": "Таблица политик",
  "pageMultiwan.selector": "Селектор трафика (исходный CIDR)",
  "pageMultiwan.members": "Члены группы",
  "pageMultiwan.probes": "Проверки доступности",
  "pageMultiwan.addMember": "Добавить члена",
  "pageMultiwan.addProbe": "Добавить проверку",
  "pageMultiwan.remove": "Удалить",
  "pageMultiwan.selections": "Текущий выбор",
  "pageMultiwan.health": "Состояние членов",
  "pageMultiwan.savedOk": "Топология сохранена и записана на диск.",
  "pageMultiwan.runtimeUnavailable":
    "Мониторинг доступен. Для изменения маршрутов нужны проверенный привилегированный launcher и Safe Apply; редактирование в этом превью недоступно.",
  "pageMultiwan.saveFailed": "Сохранение не удалось. Ничего не изменено.",
  "pageMultiwan.confirmReplace":
    "Заменить всю multi-WAN-топологию? Прежняя топология будет перезаписана после подтверждения бэкендом.",
  "pageMultiwan.noGroups": "Группы отказоустойчивости не настроены.",
  "pageMultiwan.colMember": "Член",
  "pageMultiwan.colInterface": "Интерфейс",
  "pageMultiwan.colGateway": "Шлюз",
  "pageMultiwan.colWeight": "Вес",
  "pageMultiwan.colTarget": "Цель проверки",
  "pageMultiwan.colMethod": "Метод",
  "pageMultiwan.colBoundTo": "Привязка",
  "pageMultiwan.colReason": "Причина",
  "pageMultiwan.colSelected": "Выбран",
  "pageMultiwan.colLoss": "Потери",
  "pageMultiwan.colRtt": "RTT",
  "pageCapabilities.title": "Оборудование и возможности",
  "pageCapabilities.subtitle":
    "Что этот компьютер умеет на самом деле — по данным наблюдения.",
  "pageCapabilities.colFeature": "Возможность",
  "pageCapabilities.colState": "Состояние",
  "pageCapabilities.colDetail": "Подробности",
  "pageCapabilities.available": "Доступно",
  "pageCapabilities.unavailable": "Недоступно",
  "pageCapabilities.architecture": "Архитектура",
  "pageCapabilities.kernel": "Ядро",
  "pageCapabilities.ipv6": "IPv6",
  "pageCapabilities.firewallEngine": "Межсетевой экран (nftables)",
  "pageCapabilities.wireless": "Беспроводная сеть",
  "pageCapabilities.cellular": "Мобильная сеть (ModemManager)",
  "pageCapabilities.storage": "Хранилище состояния агента",
  "pageCapabilities.binaries": "Необходимые бинарники",
  "pageCapabilities.storageFree": "свободно",
  "pageCapabilities.readonlyFs": "файловая система только для чтения",
  "pageCapabilities.loadFailed": "Возможности недоступны на этом хосте.",

  /* ActionBar */
  "actionbar.idleAllGood": "Ожидающих изменений нет",
  "actionbar.idleQuiet": "Тихо · нечего применять",
  "actionbar.idleStale": "Время последнего обновления не подтверждено.",
  "actionbar.pending": (n: number) =>
    `${n} ${pluralRu(n, "изменение", "изменения", "изменений")} ожидают применения`,
  "actionbar.apply": "Проверить и применить",
  "actionbar.discard": "Отменить все",
  "actionbar.applying": "Применяется…",
  "actionbar.confirmRequired": (s: number) =>
    `Требуется подтверждение · авто-откат через ${s} с`,
  "actionbar.confirm": "Подтвердить",
  "actionbar.rollback": "Откатить",
  "actionbar.failed": "Применение не удалось",
  "actionbar.failedRecovery": "Открыть восстановление",

  /* Health */
  "health.healthy": "Здоровье",
  "health.needsAttention": "Требует внимания",
  "health.statusIncomplete": "Неполные данные",
  "health.observationUntrusted": "Данные могли устареть",
  "health.unavailable": "Недоступно",
  "health.observationFresh": "Данные обновлены",
  "health.observationStale": "Данные устарели",
  "health.observationNone": "Нет наблюдения",

  /* Search overlay */
  "search.headingPages": "Страницы",
  "search.headingObjects": "Устройства и адреса",
  "search.headingSections": "Разделы",
  "search.headingActions": "Действия",
  "search.placeholder": "Поиск страниц и справки",
  "search.openHint": "Закрыть · Esc",
  "search.empty": "Ничего не найдено",
  "search.emptyHint": "Попробуйте другое имя, роль или раздел.",
  "search.tooShort": "Продолжайте вводить",
  "search.tooShortHint": "Нужно хотя бы два символа.",
  "search.resultsHint": (n: number) =>
    `${n} ${pluralRu(n, "результат", "результата", "результатов")} · ↵ чтобы открыть · ↑↓ для перехода`,

  /* Empty states */
  "empty.wireguardPeers.title": "Пир-узлов пока нет",
  "empty.wireguardPeers.body":
    "Пир-узлы WireGuard позволяют другим устройствам безопасно подключаться к этой сети. Создайте пир-узел, чтобы выпустить ключ и конфигурацию.",
  "empty.wireguardPeers.action": "Добавить пир-узел WireGuard",
  "empty.firewallRules.title": "Пользовательских правил нет",
  "empty.firewallRules.body":
    "Трафик идёт по политике по умолчанию. Добавьте правило, чтобы разрешить, отклонить или заблокировать нужные потоки.",
  "empty.firewallRules.action": "Создать правило межсетевого экрана",
  "empty.dhcpLeases.title": "Пока никто не запросил адрес",
  "empty.dhcpLeases.body":
    "За текущее окно наблюдения ни одно устройство не получило адрес.",
  "empty.dhcpLeases.action": "Показать области DHCP",
  "empty.xray.title": "Профилей Xray нет",
  "empty.xray.body":
    "Создайте профиль, чтобы выдать клиентский доступ. Каждый профиль описывает пользователя и его правила маршрутизации.",
  "empty.xray.action": "Создать профиль Xray",
  "empty.sites.title": "Сайтов репликации нет",
  "empty.sites.body":
    "Сайты связывают это устройство с другими установками DuckOS, чтобы конфигурация и состояние перемещались вместе.",
  "empty.sites.action": "Добавить сайт",
  "empty.vpn.title": "VPN не настроен",
  "empty.vpn.body":
    "Настройте WireGuard или Xray, чтобы открыть это устройство в удалённой сети или для удалённых клиентов.",
  "empty.interfaces.title": "Интерфейсов нет",
  "empty.interfaces.body":
    "Сейчас не видно ни одного интерфейса. Проверьте, что ядро сообщает хотя бы об одном устройстве.",
  "empty.routes.title": "Маршрутов нет",
  "empty.routes.body": "Маршруты появятся здесь, как только ядро узнает о них.",
  "empty.routes.action": "Создать первый объект",
  "empty.dns.title": "DNS не настроен",
  "empty.dns.body":
    "Добавьте резолвер, чтобы устройство знало, куда отправлять DNS-запросы.",
  "empty.dns.action": "Добавить DNS-зону",
  "empty.interfaces.action": "Добавить интерфейс",
  "empty.services.title": "Служб нет",
  "empty.services.body":
    "Сейчас служб нет. Новые службы появятся после первого цикла наблюдения.",
  "empty.generic.title": "Здесь пока пусто",
  "empty.generic.body":
    "Сейчас этот вид пуст. Когда соответствующая функция будет настроена, элементы появятся здесь.",
  "empty.generic.action": "Создать первый объект",

  /* Inspector */
  "inspector.tabs.what": "Что это?",
  "inspector.tabs.why": "Зачем это?",
  "inspector.tabs.risk": "Что меняется, если я редактирую?",
  "inspector.tabs.example": "Пример",
  "inspector.openCTA": "Открыть справку страницы",
  "inspector.technicalDetails": "Технические детали",
  "inspector.noObjectSelected": "Выберите строку, чтобы увидеть детали.",
  "inspector.kind": "Тип",
  "inspector.snapshot": "Снимок",
  "inspector.objectId": "Идентификатор объекта",

  /* Per-domain Inspector copy */
  "inspector.domain.network.interface.what":
    "Интерфейсы — физические и виртуальные сетевые подключения на этом маршрутизаторе: LAN, WAN, мосты, VLAN, туннели.",
  "inspector.domain.network.interface.why":
    "Просмотрите активные подключения. Здесь удобно проверить, что порт поднят, и какие IPv4/IPv6-адреса ему назначены.",
  "inspector.domain.network.interface.risk":
    "Чтение всегда безопасно. Редактирование может изменить состав интерфейсов и разорвать активные сессии.",
  "inspector.domain.network.interface.example":
    "eth0 — внешний WAN-порт — отображается как administratively up с одним IPv4 и одним IPv6-адресом от провайдера.",

  "inspector.domain.network.address.what":
    "IP-адрес привязан к конкретному интерфейсу. Вместе с длиной префикса он определяет подсеть, в которой участвует интерфейс.",
  "inspector.domain.network.address.why":
    "Узнайте, какой интерфейс владеет нужным адресом, длину префикса и убедитесь, что адрес сейчас доступен.",
  "inspector.domain.network.address.risk":
    "Чтение безопасно. Редактирование может перенести адрес между интерфейсами и нарушить работу активных сессий.",
  "inspector.domain.network.address.example":
    "192.0.2.1/24 на eth0 относится к LAN-мосту, а 203.0.113.4/32 на eth1 — это WAN-адрес от провайдера.",

  "inspector.domain.network.firewall.rule.what":
    "Правила firewall определяют, какой трафик разрешён, отклонён или отброшен между сетями. Правила применяются по порядку до первого совпадения.",
  "inspector.domain.network.firewall.rule.why":
    "Добавляйте исключения к политике по умолчанию — например, чтобы открыть сервис на LAN или заблокировать конкретный адрес.",
  "inspector.domain.network.firewall.rule.risk":
    "Ошибка в правиле может заблокировать доступ к маршрутизатору или открыть сервисы наружу. Изменения проходят через Safe Apply.",
  "inspector.domain.network.firewall.rule.example":
    "Разрешить TCP 443 с LAN на конкретный внутренний хост, чтобы домашняя панель была доступна с телефона по Wi-Fi.",

  "inspector.domain.network.firewall.set.what":
    "Наборы firewall — это группы адресов, портов или интерфейсов, на которые правила могут ссылаться по имени.",
  "inspector.domain.network.firewall.set.why":
    "Определите набор один раз и используйте его во многих правилах, чтобы политика оставалась читаемой и обновлялась в одном месте.",
  "inspector.domain.network.firewall.set.risk":
    "Переименование или удаление набора ломает все правила, которые на него ссылаются.",
  "inspector.domain.network.firewall.set.example":
    "Набор «guest-clients» содержит все адреса гостевого моста — одно правило открывает гостям только интернет.",

  "inspector.domain.network.lease.what":
    "DHCP-lease — это временная привязка MAC-адреса к IP-адресу, выданная DHCP-сервером.",
  "inspector.domain.network.lease.why":
    "Смотрите, какие устройства получили адрес, когда истекает lease и из какого диапазона он выдан.",
  "inspector.domain.network.lease.risk":
    "Чтение безопасно. Удаление lease принудит клиента получить новый адрес при следующем обращении.",
  "inspector.domain.network.lease.example":
    "Phone-on-wifi — 192.168.1.42 — lease действует 12 часов из домашнего диапазона.",

  "inspector.domain.wireguard.server.what":
    "WireGuard-сервер — это публичная сторона VPN: он слушает UDP-порт и принимает подключения от настроенных peer-ов.",
  "inspector.domain.wireguard.server.why":
    "Создайте сервер, если нужно открыть LAN, направить весь клиентский трафик через маршрутизатор или связать две площадки.",
  "inspector.domain.wireguard.server.risk":
    "Неверный порт или ключ не позволят peer-ам подключиться. Смена ключа делает недействительной конфигурацию всех peer-ов.",
  "inspector.domain.wireguard.server.example":
    "Сервер «home-vpn» слушает UDP 51820 в туннеле 10.66.0.0/24 и направляет весь клиентский трафик через WAN.",

  "inspector.domain.wireguard.peer.what":
    "WireGuard peer — это один клиент или удалённая площадка, которая подключается к WireGuard-серверу на этом маршрутизаторе.",
  "inspector.domain.wireguard.peer.why":
    "Добавьте peer для каждого устройства или площадки в VPN. У каждого peer-а своя пара ключей и адрес в туннеле.",
  "inspector.domain.wireguard.peer.risk":
    "Удаление peer-а сразу отключает устройство от VPN. Публичный ключ peer-а после удаления восстановить нельзя.",
  "inspector.domain.wireguard.peer.example":
    "Peer «alice-laptop» подключается с телефона в роуминге и получает фиксированный туннельный адрес 10.66.0.2.",

  "inspector.domain.xray.server.what":
    "Xray-сервер — это прокси-узел, работающий на маршрутизаторе и пересылающий трафик настроенных пользователей.",
  "inspector.domain.xray.server.why":
    "Настройте Xray-сервер, когда нужно, чтобы пользователи выходили в интернет через этот маршрутизатор по заданному протоколу и порту.",
  "inspector.domain.xray.server.risk":
    "Неверный транспорт или учётные данные сделают подключение невозможным для всех пользователей. Выбор протокола влияет на совместимость.",
  "inspector.domain.xray.server.example":
    "Сервер «edge-1» принимает VLESS+Reality на TCP 443 и отправляет пользовательский трафик в WAN.",

  "inspector.domain.xray.user.what":
    "Xray-пользователь — это клиент Xray-сервера с учётными данными. У каждого свой UUID, шифрование и лимиты трафика.",
  "inspector.domain.xray.user.why":
    "Создайте по пользователю на человека или устройство. Пользователь получает строку подключения или ссылку для клиента.",
  "inspector.domain.xray.user.risk":
    "Удаление пользователя сразу отзывает его доступ. Удалённого пользователя нельзя восстановить без экспортированных учётных данных.",
  "inspector.domain.xray.user.example":
    "Пользователь «family-phone» использует UUID-аутентификацию, flow «xtls-rprx-vision» и 100 ГБ в месяц.",

  "inspector.domain.dns.zone.what":
    "DNS-зона — это часть пространства имён, для которой этот маршрутизатор авторитативен, например локальная домашняя зона.",
  "inspector.domain.dns.zone.why":
    "Посмотрите, какие зоны существуют, какие записи в них хранятся и какие серверы их обслуживают.",
  "inspector.domain.dns.zone.risk":
    "Чтение безопасно. Изменение зон может повлиять на то, как разрешаются имена в LAN.",
  "inspector.domain.dns.zone.example":
    "Зона «home.lan» обслуживает записи всех устройств LAN и перенаправляет неизвестные имена на внешние резолверы.",

  "inspector.domain.dhcp.subnet.what":
    "DHCP-подсеть — это пул адресов и параметры (шлюз, DNS, время lease), выдаваемые клиентам в сегменте сети.",
  "inspector.domain.dhcp.subnet.why":
    "Создайте одну DHCP-подсеть на каждый сегмент LAN. В ней задаётся диапазон адресов, которые сервер вправе выдавать.",
  "inspector.domain.dhcp.subnet.risk":
    "Неверные шлюз или DNS могут изолировать клиентов от интернета или от локального разрешения имён.",
  "inspector.domain.dhcp.subnet.example":
    "Подсеть «lan-home» выдаёт 192.168.1.100–192.168.1.250 с временем lease 24 часа; шлюз и DNS — сам маршрутизатор.",

  "inspector.domain.route.map.what":
    "Route map сопоставляет и переписывает атрибуты маршрутов — например, задаёт local preference для префикса, анонсируемого BGP peer-у.",
  "inspector.domain.route.map.why":
    "Используется в BGP и policy routing. Создавайте route map, когда нужно контролировать, какие маршруты принимаются, анонсируются или изменяются.",
  "inspector.domain.route.map.risk":
    "Route map с пустым «permit» может непреднамеренно пропустить все префиксы. Всегда добавляйте явный deny или match.",
  "inspector.domain.route.map.example":
    "Map «set-localpref-200» сопоставляет prefix-list «customer-routes» и поднимает local preference до 200 для принятых маршрутов.",

  "inspector.domain.bgp.peer.what":
    "BGP peer — это соседний маршрутизатор, с которым этот маршрутизатор обменивается информацией о маршрутах.",
  "inspector.domain.bgp.peer.why":
    "Настройте peer-а, чтобы получать маршруты от внешнего провайдера или анонсировать свои собственные префиксы.",
  "inspector.domain.bgp.peer.risk":
    "Неверно настроенный peer может флапать или анонсировать ненужные префиксы. Соседи должны согласовать ASN, hold time и аутентификацию.",
  "inspector.domain.bgp.peer.example":
    "Peer «upstream-A» подключается к ASN 64500 по TCP 179 с BGP MD5-аутентификацией и анонсирует 203.0.113.0/24.",

  "inspector.domain.ospf.area.what":
    "Область OSPF — это логическая группа маршрутизаторов и каналов внутри автономной системы OSPF.",
  "inspector.domain.ospf.area.why":
    "Просмотрите топологию областей и маршрутизаторы, участвующие в каждой из них.",
  "inspector.domain.ospf.area.risk":
    "Неверная конфигурация области может сломать внутриобластную маршрутизацию. По умолчанию только чтение.",
  "inspector.domain.ospf.area.example":
    "Область 0.0.0.0 (backbone) связывает этот маршрутизатор с остальной сетью площадки.",

  "inspector.domain.qos.class.what":
    "Класс QoS объединяет трафик, который должен обрабатываться одинаково, например голосовой трафик с низкой задержкой.",
  "inspector.domain.qos.class.why":
    "Определите класс для каждого типа трафика, затем прикрепите к нему очереди, шейпинг или полисинг.",
  "inspector.domain.qos.class.risk":
    "Изменение класса влияет на все потоки, которые ему соответствуют. Неверный класс может задушить другой трафик.",
  "inspector.domain.qos.class.example":
    "Класс «voice» соответствует UDP 5060 и 10000–20000 и помещается в приоритетную очередь.",

  "inspector.domain.page.network":
    "Просмотрите все активные интерфейсы на этом маршрутизаторе. Только чтение; полная настройка — в связанных подразделах.",
  "inspector.domain.page.wan":
    "Управляйте подключениями к провайдеру. Редактируйте, только если понимаете новые значения: изменения проходят через Safe Apply.",
  "inspector.domain.page.lan":
    "Настройте локальные сети и подключённых к ним клиентов. Изменения могут кратковременно отключить Wi-Fi-клиентов.",
  "inspector.domain.page.routes":
    "Просмотр и редактирование таблицы маршрутизации и BGP-сессий. Только чтение; правки route map применяются сразу.",
  "inspector.domain.page.firewall":
    "Здесь живут пользовательские правила firewall. Политика по умолчанию применяется, пока нет явного совпадения.",
  "inspector.domain.page.dns":
    "Посмотрите зоны, которые обслуживает этот маршрутизатор, и внешние резолверы, на которые он перенаправляет запросы.",
  "inspector.domain.page.dhcp":
    "Активные lease-ы и настроенные подсети. Удаление lease-а заставит клиента получить новый адрес при следующем обращении.",
  "inspector.domain.page.services":
    "Прочтите состояние каждой подсистемы: слушающие сокеты, здоровье процессов, последняя ошибка. Изменения через Safe Apply.",

  /* Legacy chrome strings */
  "chrome.filter": "Фильтр",
  "chrome.typeToFilter": "Введите для фильтра…",
  "chrome.allAvailability": "Все",
  "chrome.availableOnly": "Доступные",
  "chrome.nonAvailable": "Недоступные",
  "chrome.availability": "Доступность",
  "chrome.create": "Создать",
  "chrome.edit": "Изменить",
  "chrome.delete": "Удалить",
  "chrome.actions": "Действия",
  "chrome.ofTotal": (n: number, total: number) => `${n} из ${total}`,
  "chrome.technicalDetails": "Технические детали",
  "chrome.collectionSnapshot": "Внутренний снимок",
  "chrome.emptyKind": "Пока ничего нет.",
  "chrome.total": "Всего",
  "chrome.active": "Активно",
  "chrome.issues": "Проблем",

  /* V4 page chrome */
  "v4.allTechnicalColumns": "Показать технические колонки",
  "v4.hideTechnicalColumns": "Скрыть технические колонки",
  "v4.emptyFor": "Нет элементов для этого вида.",
  "v4.viewFull": "Открыть в Полном режиме",
  "v4.refresh": "Обновить",
  "v4.copyAction": "Скопировать",
  "v4.copied": "Скопировано",
  "v4.since": "с",
  "v4.units.bytes": (n: number) => formatBytes(n),
  "v4.units.percent": (n: number) => `${Math.round(n)}%`,

  /* Speed Lab (P090) */
  "speedlab.title": "Duck Speed Lab",
  "speedlab.subtitle":
    "Ограниченные замеры задержки, HTTP и пропускной способности по списку разрешённых целей. Каждый запуск изолирован на стороне агента.",
  "speedlab.newProbe": "Новый замер",
  "speedlab.kind": "Тип замера",
  "speedlab.kindLatency": "Задержка (RTT TCP-хэндшейка)",
  "speedlab.kindHttp": "HTTP (RTT HEAD)",
  "speedlab.kindThroughput": "Пропускная способность (тело HTTP GET)",
  "speedlab.host": "Хост",
  "speedlab.port": "Порт",
  "speedlab.url": "URL",
  "speedlab.duration": "Длительность (секунды, 1–30)",
  "speedlab.samples": "Лимит выборки (1–1024)",
  "speedlab.label": "Метка (необязательно)",
  "speedlab.start": "Запуск",
  "speedlab.cancel": "Отмена",
  "speedlab.state": "Состояние",
  "speedlab.stateIdle": "Ожидание",
  "speedlab.stateRunning": "Выполняется",
  "speedlab.stateCompleted": "Завершено",
  "speedlab.stateFailed": "Ошибка",
  "speedlab.stateCancelled": "Отменено",
  "speedlab.results": "Результаты",
  "speedlab.resultSamples": "Выборок",
  "speedlab.resultMin": "Минимум",
  "speedlab.resultAvg": "Среднее",
  "speedlab.resultMax": "Максимум",
  "speedlab.resultP50": "p50",
  "speedlab.resultP95": "p95",
  "speedlab.resultP99": "p99",
  "speedlab.resultBytes": "Передано байт",
  "speedlab.resultSeconds": "Прошло (секунды)",
  "speedlab.resultBps": "Пропускная способность (байт/с)",
  "speedlab.resultMbps": "Пропускная способность (Мбит/с)",
  "speedlab.caveat":
    "Это пропускная способность до выбранной цели, а не скорость Интернета.",
  "speedlab.emptyState": "Настройте замер и нажмите «Запуск».",
  "speedlab.colMetric": "Метрика",
  "speedlab.colValue": "Значение",
  "speedlab.colCaveat": "Примечание",
  "speedlab.invalidUrl": "URL должен начинаться с http:// или https://",
  "speedlab.hostRequired": "Для замера задержки требуется хост",
  "speedlab.portRequired": "Для замера задержки требуется порт",
  "speedlab.probeId": "Замер",
  "speedlab.startedAt": "запущен",
  "speedlab.finishedAt": "завершён",
  "speedlab.notPing": "RTT TCP-хэндшейка — это не ICMP ping.",

  /* UPnP / NAT-PMP / PCP / Wake (P065) */
  "upnp.title": "Обнаружение сервисов",
  "upnp.subtitle":
    "Динамические пробросы портов и Wake-on-LAN. По умолчанию отключено. Включайте только на доверенной LAN/VLAN.",
  "upnp.serviceStatus": "Состояние сервиса",
  "upnp.protocolUpnp": "UPnP IGD",
  "upnp.protocolNatpmp": "NAT-PMP",
  "upnp.protocolPcp": "PCP",
  "upnp.protocolWake": "Wake-on-LAN",
  "upnp.serviceOff": "Отключено",
  "upnp.serviceOn": "Включено",
  "upnp.trustedNetworks": "Доверенные сети",
  "upnp.activeMappings": "Активные пробросы",
  "upnp.wakeAction": "Разбудить устройство",
  "upnp.enable": "Включить",
  "upnp.disable": "Отключить",
  "upnp.revoke": "Отозвать",
  "upnp.wake": "Разбудить",
  "upnp.wakeMac": "MAC-адрес цели",
  "upnp.wakeNetwork": "Сетевой интерфейс",
  "upnp.wakeSent": "Пакет отправлен",
  "upnp.warning":
    "Динамические пробросы портов по умолчанию отключены. Включайте только на доверенных LAN.",
  "upnp.mappingProtocol": "Протокол",
  "upnp.mappingClient": "Клиент",
  "upnp.mappingExternalPort": "Внешний порт",
  "upnp.mappingInternal": "Внутренний адрес",
  "upnp.mappingAge": "Возраст",
  "upnp.mappingExpires": "Истекает",
  "upnp.mappingSource": "Источник",
  "upnp.protocolsLabel": "Включённые протоколы",
  "upnp.ttlLabel": "TTL проброса (секунды)",
  "upnp.allowListLabel": "Разрешённые клиенты (CIDR)",
  "upnp.runtimeState": "Состояние среды исполнения",
  "upnp.disabledByChoice": "Отключено оператором — это не сбой.",
  "upnp.noMappings": "На этой сети нет активных пробросов.",
  "upnp.macInvalid":
    "MAC должен состоять из шести hex-октетов через двоеточие.",
  "upnp.sendWake": "Отправить magic-пакет",
  "upnp.notOnline":
    "Wake только подтверждает отправку пакета, а не то, что устройство включилось.",
  "upnp.listenersTitle": "Прослушиватели протоколов",
  "upnp.listenersOff": "Прослушиватели протоколов не запущены.",
  "upnp.listenersExternal": "Наблюдаемый внешний адрес",
  "upnp.listenersRequests": "Обработано запросов",
  "upnp.listenersDenied": "Отклонено запросов",
  "upnp.listenersCreated": "Создано пробросов",
  "upnp.rejectionsTitle": "Отклонённые запросы",
  "upnp.noRejections": "Отклонённых запросов нет.",
};

const de: V4Bundle = {
  "state.loading.title": "Wird geladen",
  "state.empty.title": "Noch keine Einträge",
  "state.error.title": "System nicht erreichbar",
  "state.degraded.title": "Einige Daten sind veraltet",
  "state.permission.title": "Zugriff verweigert",
  "state.missing-contract.title": "Daten noch nicht verfügbar",
  "state.stale.title": "Veraltete Daten",
  "state.unsupported.title": "Nicht unterstützt",
  "state.intentionally-disabled.title": "Funktion deaktiviert",
  "state.loading.body": "Systemdaten werden abgerufen…",
  "state.empty.body": "Keine Einträge vorhanden.",
  "state.error.body":
    "Keine Antwort von der API. Prüfen Sie die DuckOS-Dienste.",
  "state.degraded.body": "Einige Werte konnten nicht abgerufen werden.",
  "state.permission.body":
    "Ihre Rolle erlaubt keinen Zugriff auf diese Ansicht.",
  "state.missing-contract.body":
    "Die API liefert noch keine Daten für diese Seite.",
  "state.stale.body": "Die letzten verfügbaren Daten werden angezeigt.",
  "state.unsupported.body":
    "Auf diesem System fehlen erforderliche Komponenten.",
  "state.intentionally-disabled.body":
    "Ein Administrator hat diese Funktion deaktiviert.",
  "tunnels.about":
    "Hier sehen Sie den Status externer Tunnel. Konfigurieren, starten und stoppen Sie diese in NetBird oder Tailscale.",
  "tunnels.installedCount": "Installierte Dienste",
  "tunnels.runningCount": "Aktive Dienste",
  "tunnels.services": "Externe Dienste",
  "tunnels.none": "Keine externen Dienste gefunden.",
  "tunnels.interfaces": "Externe WireGuard-Schnittstellen",
  "tunnels.noLinks": "Keine externen WireGuard-Schnittstellen gefunden.",
  "tunnels.service": "Dienst",
  "tunnels.install": "Installation",
  "tunnels.status": "Status",
  "tunnels.details": "Details",
  "tunnels.installed": "Installiert",
  "tunnels.absent": "Nicht installiert",
  "tunnels.running": "Aktiv",
  "tunnels.stopped": "Inaktiv",
  "tunnels.foot":
    "wg0 und Schnittstellen mit dem Präfix wg- sind hier ausgeblendet. DuckOS-Tunnel finden Sie unter WireGuard.",
  "tunnels.bad": "Tunnelstatus nicht verfügbar",
  "tunnels.badBody":
    "Keine gültigen Tunneldaten erhalten. Laden Sie die Seite erneut.",

  "portal.safeApplyUnavailable":
    "Änderungen am Gastnetz sind erst mit bestätigtem Safe Apply und Rücksetzung verfügbar.",
  "routerProxy.protectDNS":
    "LAN-DNS-Anfragen zur gewählten DNS-Route umleiten und DoT blockieren (erforderlich).",
  "routerProxy.dnsRequired":
    "Vor der Prüfung der Proxy-Regeln den DNS-Schutz aktivieren.",
  "routerProxy.title": "Xray-Routing",
  "routerProxy.description":
    "Routen für LAN-Clients und deren DNS-Anfragen auswählen.",
  "routerProxy.scopeNotice":
    "TCP- und DNS-Regeln für ausgewählte IPv4/IPv6-Clients. Anderer IPv6-Verkehr in diesen LANs wird blockiert. HTTPS-DNS auf Port 443 folgt der normalen Verkehrsregel und wird nicht als DNS abgefangen.",
  "routerProxy.invalidFields":
    "Pflichtfelder prüfen und entweder eine Domain- oder eine Zielregel verwenden.",
  "routerProxy.receiptMissing":
    "Der Server hat den Abschluss nicht bestätigt. Vor dem Fortfahren den aktuellen Zustand abrufen.",
  "routerProxy.readback": "Gespeicherte Konfiguration und Laufzeit",
  "routerProxy.revision": "Konfigurationsrevision",
  "routerProxy.savedClients": "Gespeicherte Client-Regeln",
  "routerProxy.runtimeActive":
    "Xray läuft; die Erreichbarkeit des Ziels ist noch nicht bestätigt.",
  "routerProxy.runtimeInactive": "Xray läuft nicht.",
  "routerProxy.unavailable":
    "Konfiguration nicht verfügbar: Laufzeit oder Berechtigungen unterstützen diesen Vorgang nicht.",
  "routerProxy.refresh": "Vom Server aktualisieren",
  "routerProxy.udpUnavailable":
    "Allgemeine UDP-Weiterleitung ist nicht verfügbar; nur DNS über UDP wird unterstützt.",
  "routerProxy.fallbackUnavailable":
    "Automatischer Wechsel zur direkten Verbindung ist nicht verfügbar.",
  "routerProxy.pending": "Bestätigung ausstehend",
  "routerProxy.deadline": "Verbleibende Zeit",
  "routerProxy.confirm": "Verbindung bestätigen",
  "routerProxy.rollback": "Zurücksetzen",
  "routerProxy.saved": "Der Server hat die Änderung bestätigt und gespeichert.",
  "routerProxy.outbounds": "Ausgehende Verbindungen",
  "routerProxy.id": "Kennung",
  "routerProxy.protocol": "Protokoll",
  "routerProxy.address": "Server-IP-Adresse",
  "routerProxy.port": "Port",
  "routerProxy.serverName": "TLS-Servername",
  "routerProxy.credential": "Zugangsdatenreferenz",
  "routerProxy.caBundle": "Referenz der vertrauenswürdigen CA (optional)",
  "routerProxy.credentialHint":
    "Referenzformat: vaultId/revision/keyId. Zugangsdaten zuerst im geschützten Speicher erstellen. SOCKS erfordert ein vertrauenswürdiges privates Netz.",
  "routerProxy.addOutbound": "Verbindung hinzufügen oder ersetzen",
  "routerProxy.remove": "Entfernen",
  "routerProxy.clients": "LAN-Client-Regeln",
  "routerProxy.interface": "LAN-Schnittstelle",
  "routerProxy.sources": "Client-IP-Adressen oder CIDRs",
  "routerProxy.defaultOutbound": "Standardroute",
  "routerProxy.dnsResolver": "DNS-Resolver-IP-Adresse",
  "routerProxy.dnsOutbound": "DNS-Route",
  "routerProxy.domains": "Domainregel (optional)",
  "routerProxy.destinations": "Ziel-CIDR-Regel (optional)",
  "routerProxy.ruleOutbound": "Regelroute",
  "routerProxy.modeFailClosed":
    "Bei Tunnelausfall wird der ausgewählte Verkehr blockiert.",
  "routerProxy.addClient": "Client-Regel hinzufügen oder ersetzen",
  "routerProxy.disableRouting": "Xray-Routing-Konfiguration entfernen",
  "routerProxy.review": "Änderungen prüfen",
  "routerProxy.reviewNotice":
    "Der Server hat den Entwurf geprüft. Nach dem Anwenden beginnt das Bestätigungsfenster; vor der Bestätigung die Verbindung prüfen.",
  "routerProxy.apply": "Mit Rücksetzschutz anwenden",
  "routerProxy.direct": "Direkt",
  "routerProxy.block": "Blockieren",
  /* Page meta */
  "pageMeta.title": "Seite",
  "pageMeta.designOnly": "Design-Entwurf",
  "pageMeta.readOnly": "Schreibgeschützt",
  "pageMeta.configurable": "Konfigurierbar",
  "pageMeta.irreversible": "Irreversibel",

  "topbar.searchOpen": "Suche",
  "topbar.openSearchHint": "Seiten und Hilfe suchen",
  "topbar.openInspector": "Hilfe zur Seite",
  "topbar.themeToggle": "Thema wechseln",
  "nav.openMenu": "Navigation öffnen",
  "dash.internet": "Internet",
  "dash.wan": "Aktiver Uplink",
  "dash.via": "über",
  "dash.noDefaultRoute": "keine Standardroute",
  "dash.noGateway": "kein Gateway beobachtet",
  "dash.trafficNow": "Traffic aktuell",
  "dash.trafficHistory": "Download-Verlauf",
  "dash.cpuHistory": "CPU-Verlauf",
  "mon.watchdogSafe": "Safe Mode ist aktiv:",
  "mon.watchdogPersist": "Problem beim Persistieren des Watchdog-Status:",
  "wifi.capable": "WLAN-Funkmodul vorhanden",
  "wifi.notCapable": "WLAN ist nicht verfügbar:",
  "wifi.planTitle": "Konfigurierte Netze",
  "wifi.planEmpty": "Keine Netze konfiguriert.",
  "wifi.colSsid": "SSID",
  "wifi.colBand": "Band",
  "wifi.colChannel": "Kanal",
  "wifi.colSecurity": "Sicherheit",
  "wifi.colRuntime": "Laufzeit",
  "wifi.colClients": "Clients",
  "wifi.editPlan": "Netz bearbeiten",
  "wifi.editTitle": "Netzplan",
  "wifi.savePlan": "Plan speichern",
  "wifi.cancelEdit": "Abbrechen",
  "wifi.safeApplyUnavailable":
    "WLAN-Aktivierung ist bis zur Integration von geschützter Anwendung und Wiederherstellung nicht verfügbar. Ein gespeicherter Plan aktiviert kein Funkgerät.",
  "cellular.safeApplyUnavailable":
    "Mobilfunkaktivierung ist bis zur Integration von geschützter WAN-Anwendung und Wiederherstellung nicht verfügbar. Ein gespeicherter Plan verbindet das Modem nicht.",
  "dnsEditor.errUpstream":
    "Die Resolver-Adresse muss ein g\u00fcltiges IPv4/IPv6-Format haben (nicht 0.0.0.0).",
  "dnsEditor.errName":
    "Der Datensatzname muss ein g\u00fcltiger Hostname sein (a-z, 0-9, Punkte, Bindestriche).",
  "dnsEditor.errAddress":
    "Die Datensatz-Adresse muss ein g\u00fcltiges IPv4/IPv6-Format haben.",
  "dnsEditor.errDuplicate": "Dieser Eintrag ist bereits in der Liste.",
  "dnsEditor.errTooMany":
    "Es sind h\u00f6chstens 16 Upstream-Server unterst\u00fctzt.",
  "dnsEditor.errTooManyRecords":
    "Es sind h\u00f6chstens 256 lokale Datens\u00e4tze unterst\u00fctzt.",
  "dnsEditor.evUpstreams": "Upstreams",
  "dnsEditor.evRecords": "lokale Datens\u00e4tze",
  "dnsEditor.evPolicy": "Leak-Schutz",
  "dnsEditor.upstreamsTitle": "DNS-Upstreams",
  "dnsEditor.upstreamsEmpty":
    "Keine Upstreams konfiguriert. Der Resolver nutzt seine Standardwerte.",
  "dnsEditor.colUpstream": "Resolver",
  "dnsEditor.remove": "Entfernen",
  "dnsEditor.addUpstream": "Upstream hinzuf\u00fcgen",
  "dnsEditor.recordsTitle": "Lokale DNS-Eintr\u00e4ge",
  "dnsEditor.recordsEmpty":
    "Keine lokalen Eintr\u00e4ge. LAN-Namen l\u00f6sen \u00fcber die Upstreams auf.",
  "dnsEditor.colName": "Name",
  "dnsEditor.colAddress": "Adresse",
  "dnsEditor.addRecord": "Eintrag hinzuf\u00fcgen",
  "dnsEditor.policyTitle": "DNS-Leak-Schutz",
  "dnsEditor.policyLabel": "Richtlinie",
  "dnsEditor.policyOff":
    "Aus \u2014 Clients d\u00fcrfen eigene Resolver nutzen",
  "dnsEditor.policyRedirect":
    "Umleitung \u2014 gesamter LAN-DNS l\u00e4uft \u00fcber diesen Router",
  "dnsEditor.policyHint":
    "Der Umleitungsmodus zwingt LAN-DNS auf den Router-Resolver und blockiert ausgehendes DoT (853). Erfordert ein verwaltetes LAN.",
  "dnsEditor.applied":
    "\u00c4nderungen gepr\u00fcft und angewendet. Innerhalb des Fensters best\u00e4tigen, um festzuschreiben.",
  "dnsEditor.confirmed":
    "Konfiguration festgeschrieben. Die R\u00fcckmeldung zeigt den neuen Resolver-Zustand.",
  "dnsEditor.rolledBack":
    "Zur\u00fcckgerollt. Der vorherige Resolver-Zustand ist wiederhergestellt.",
  "dnsEditor.phasePending": "Wartet auf Best\u00e4tigung",
  "dnsEditor.phaseFailed": "Anwendung fehlgeschlagen",
  "dnsEditor.phaseApplied": "Angewendet",
  "dnsEditor.phaseRolledBack": "Zur\u00fcckgerollt",
  "dnsEditor.validateApply": "Pr\u00fcfen & anwenden",
  "dnsEditor.applying": "Wird angewendet\u2026",
  "dnsEditor.confirm": "Best\u00e4tigen",
  "dnsEditor.windowExpired": "Fenster abgelaufen",
  "dnsEditor.rollback": "Zur\u00fcckrollen",
  "dnsEditor.safeApplyHint":
    "\u00c4nderungen laufen \u00fcber den kanonischen Safe Apply: pr\u00fcfen \u2192 anwenden \u2192 im Fenster best\u00e4tigen, sonst automatisches Zur\u00fcckrollen.",
  "dnsEditor.errNotDirty": "Keine \u00c4nderungen zum Anwenden.",
  "cellular.connectAdmitted":
    "Verbindung angewendet und ausstehend. Ohne Bestätigung wird automatisch zurückgerollt",
  "cellular.disconnectAdmitted":
    "Trennung angewendet und ausstehend. Bestätigen Sie, um sie dauerhaft zu machen; Zurückrollen stellt den Kanal wieder her",
  "cellular.txPendingTitle": "Kanaltransaktion wartet auf Bestätigung.",
  "cellular.txPendingBody":
    "Das Modem läuft mit der neuen Verbindungsauffassung und rollt automatisch zurück, wenn Sie nicht bestätigen",
  "cellular.txConfirm": "Bestätigen",
  "cellular.txRollback": "Zurückrollen",
  "cellular.txConfirmed":
    "Verbindungsauffassung bestätigt und festgeschrieben.",
  "cellular.txRolledBack":
    "Verbindungsauffassung zurückgerollt. Der vorherige Kanalzustand ist wiederhergestellt.",
  "cellular.txControlFailed":
    "Die Transaktion wartet nicht mehr. Zustand aktualisieren.",
  "cellular.simPinUnlock": "PIN entsperren",
  "cellular.simPukUnlock": "Mit PUK entsperren",
  "cellular.simPinPlaceholder": "SIM-PIN",
  "cellular.simPukPlaceholder": "PUK",
  "cellular.simNewPinPlaceholder": "Neue PIN",
  "cellular.simUnlockAccepted":
    "Entsperrung angenommen. Die SIM registriert sich neu.",
  "cellular.simUnlockRefused": "Entsperren wurde abgelehnt.",
  "cellular.txFailed":
    "Die Verbindungsänderung wurde vor jeder Modemänderung abgelehnt. Nichts wurde angewendet.",
  "cellular.desiredDisconnected":
    "Eine festgeschriebene Trennung hält den Kanal unten; „Verbinden“ aktiviert ihn erneut.",
  "wifi.secretReference": "WLAN-Tresorreferenz (JSON)",
  "cellular.statusUnavailable":
    "Mobilfunkstatus ist nicht verfügbar. Frühere Beobachtungen belegen keinen aktuellen Zustand.",
  "wifi.apply": "Auf Funk anwenden",
  "wifi.applying": "Wird angewendet…",
  "wifi.applyOk": "Anfrage verarbeitet. Beobachteten Funkzustand prüfen.",
  "wifi.applyFailed":
    "Anwendung fehlgeschlagen. Fehler und Wiederherstellungszustand prüfen.",
  "wifi.applyAdmitted":
    "Funkänderung angewendet und ausstehend. Ohne Bestätigung wird automatisch zurückgerollt",
  "wifi.colBridge": "LAN-Bridge",
  "wifi.bridgeAuto": "Automatisch (einzige LAN-Bridge)",
  "wifi.txPendingTitle": "Funktransaktion wartet auf Bestätigung.",
  "wifi.txPendingBody":
    "Der Access Point läuft mit dem neuen Plan und rollt automatisch zurück, wenn Sie nicht bestätigen",
  "wifi.txConfirm": "Bestätigen",
  "wifi.txRollback": "Zurückrollen",
  "wifi.txConfirmed": "Funkänderung bestätigt und festgeschrieben.",
  "wifi.txRolledBack":
    "Funkänderung zurückgerollt. Der vorherige Zustand ist wiederhergestellt.",
  "wifi.txControlFailed":
    "Die Transaktion wartet nicht mehr. Zustand aktualisieren.",
  "wifi.txFailed":
    "Die Funkänderung wurde vor jeder Laufzeitänderung abgelehnt. Nichts wurde angewendet.",
  "wifi.txPreflight": "Funkplan wird an der echten Hardware geprüft…",
  "wifi.planSaved": "Plan gespeichert. Auf Funk anwenden, um zu aktivieren.",
  "wifi.planRejected": "Der Plan wurde abgelehnt.",
  "wifi.refresh": "Aktualisieren",
  "wifi.passHint": "Passwörter kommen beim Anwenden aus dem Tresor.",
  "cellular.unsupported": "Mobilfunk ist nicht verfügbar:",
  "cellular.stateLabel": "Verbindung",
  "cellular.simLabel": "SIM",
  "cellular.simMissing": "keine SIM",
  "cellular.activeProfile": "Ausgewähltes Profil im Plan",
  "cellular.noActiveProfile": "Kein aktives Profil",
  "cellular.planTitle": "Verbindungsprofil",
  "cellular.planEmpty": "Kein Profil konfiguriert.",
  "cellular.colName": "Name",
  "cellular.colRoaming": "Roaming",
  "cellular.colMetered": "Getaktet",
  "cellular.editPlan": "Profil bearbeiten",
  "cellular.editTitle": "Profilplan",
  "cellular.savePlan": "Profil speichern",
  "cellular.cancelEdit": "Abbrechen",
  "cellular.connect": "Verbinden",
  "cellular.connecting": "Verbinde…",
  "cellular.connectOk": "Verbunden.",
  "cellular.connectFailed": "Verbindung fehlgeschlagen",
  "cellular.disconnect": "Trennen",
  "cellular.disconnecting": "Trenne…",
  "cellular.disconnectOk": "Getrennt.",
  "cellular.disconnectFailed": "Trennen fehlgeschlagen",
  "cellular.planSaved": "Profil gespeichert.",
  "cellular.planRejected": "Das Profil wurde abgelehnt.",
  "cellular.retryInfo": "Wiederverbindungsversuch",
  "cellular.retryIn": "nächster in",
  "cellular.noPinHint":
    "Daten-SIM ohne PIN. PIN/PUK-Entsperrung und APN-Passwörter brauchen geheime Argumente, die der Agent verweigert — außerbändig konfigurieren.",
  "cellular.no": "Nein",
  "cellular.yes": "Ja",
  "dash.cpu": "CPU",
  "dash.memory": "Speicher",
  "dash.download": "Empfang",
  "dash.upload": "Senden",
  "dash.memHistory": "Speicherverlauf",
  "dash.uploadHistory": "Upload-Verlauf",
  "policy.title": "VPN-Ausfallverhalten",
  "policy.failClosed": "FAIL CLOSED",
  "policy.failClosedHint":
    "Ist die Tunntabelle leer oder der Tunnel down, erhalten Clients sofort eine unreachable-Antwort. Nichts leakt in den Direkt-Uplink.",
  "policy.default": "Standard",
  "policy.block": "BLOCK",
  "policy.blockHint":
    "Blackholed die gewählten Ziele still statt zu antworten. Für Ziele, die niemals in den Direkt-Uplink fallen dürfen.",
  "policy.fallback": "FALLBACK DIRECT",
  "policy.fallbackHint":
    "Eine leere Tabelle fällt in die Hauptroutetabelle zurück — Verkehr läuft außerhalb des Tunnels weiter.",
  "policy.fallbackLeak":
    "Warnung: dies erlaubt ausdrücklich Verkehr außerhalb des Tunnels, wenn er down ist. Ein erklärtes Leck, nie ein stiller Standard.",
  "policy.whereConfigured":
    "Policy-Regeln und ihr Ausfallmodus sind Teil des Netzwerkkandidaten und ändern sich über Safe Apply (System → Kandidat & Safe Apply).",
  "portal.status": "Portal-Status",
  "portal.enabled": "Aktiv",
  "portal.disabled": "Inaktiv",
  "portal.interface": "Gäste-Schnittstelle",
  "portal.port": "Portal-Port",
  "portal.ttl": "Sitzungsdauer",
  "portal.page": "Portalseite",
  "portal.listening": "aktiv",
  "portal.notListening": "nicht aktiv",
  "portal.lastError": "Letzter Fehler",
  "portal.sessions": "Gastsitzungen",
  "portal.noSessions": "Keine autorisierten Gäste.",
  "portal.colIp": "IP",
  "portal.colMac": "MAC",
  "portal.colExpires": "Läuft ab",
  "portal.revoke": "Widerrufen",
  "portal.authorizeIp": "Gast-IP autorisieren",
  "portal.authorize": "Autorisieren",
  "portal.grantedOk": "Sitzung erteilt.",
  "portal.actionFailed": "Aktion fehlgeschlagen:",
  "portal.rooms": "Hotelzimmer",
  "portal.roomsHint":
    "Voreinstellungen erstellen keine eigenen Zimmernetze und sperren keinen Zugang beim Auschecken.",
  "portal.noRooms": "Keine Zimmer konfiguriert.",
  "portal.colRoom": "Zimmer",
  "portal.colRoomIface": "Schnittstelle",
  "portal.colPortal": "Portal",
  "portal.colCheckout": "Abreise",
  "portal.checkout": "Voreinstellung entfernen",
  "portal.addRoom": "Zimmer hinzufügen",
  "portal.roomSaved": "Zimmer gespeichert.",
  "portal.bound": "gebunden",
  "modem.unsupported": "Modem-Bestand auf diesem Host nicht verfügbar.",
  "modem.none": "Keine Modems erkannt.",
  "modem.colDevice": "Gerät",
  "modem.colState": "Status",
  "modem.colOperator": "Betreiber",
  "modem.colTech": "Technologie",
  "modem.colSignal": "Signal",
  "modem.readonlyNote":
    "Schreibgeschützter Bestand: der Verbindungslebenszyklus ist noch nicht implementiert.",
  "mon.memHistory": "Speicher (MB)",
  "mon.rxHistory": "Download-Rate",
  "mon.txHistory": "Upload-Rate",
  "mon.reliability": "Zuverlässigkeit (Watchdog)",
  "mon.watchdogOk": "Watchdog aktiv",
  "mon.colTarget": "Ziel",
  "mon.colHealth": "Zustand",
  "mon.colRestarts": "Neustarts",
  "mon.healthy": "gesund",
  "mon.unhealthy": "gestört",
  "mon.samplesFormat": (n: number) => `${n} Messpunkte`,
  "mon.droppedFormat": (n: number) => `${n} ältere verworfen`,
  "dash.historyEmpty": "noch keine Messpunkte",
  "dash.devicesUnknown": "Gerätezahl nicht verfügbar",
  "dash.safeMode": "Abgesicherter Modus aktiv.",
  "dash.safeModeHint":
    "Automatische Neustarts sind ausgesetzt; die Wiederherstellung erfolgt durch den Operator.",
  "dash.safeModeExit": "Abgesicherten Modus verlassen",
  "dash.safeModeExitConfirm": "Bestätigen: Modus verlassen",
  "dash.safeModeExitFailed":
    "Das Verlassen des abgesicherten Modus ist fehlgeschlagen.",
  "dash.trafficHistoryHint": (n: number) => `${n} Messpunkte (begrenzter Ring)`,
  "dash.devicesFormat": (n: number) => `${n} DHCP-Geräte`,
  "dash.lastValue": (v: number) => `zuletzt ${v}%`,
  "nav.closeMenu": "Navigation schließen",
  "nav.collapseSidebar": "Seitenleiste einklappen",
  "nav.expandSidebar": "Seitenleiste ausklappen",
  "nav.safemode": "Abgesicherter Modus",
  "nav.allHealthy": "Alle Systeme betriebsbereit",
  "nav.attention": "Aufmerksamkeit erforderlich",
  "topbar.themeLight": "Hell",
  "topbar.themeSystem": "System folgen",
  "topbar.themeDark": "Dunkel",
  "topbar.localeSelect": "Sprache",
  "topbar.endSession": "Sitzung beenden",
  "topbar.modeEasy": "Einfach",
  "topbar.modeFull": "Voll",

  "shell.skipToMain": "Zum Inhalt springen",
  "shell.primaryNav": "Hauptnavigation",

  "rail.network": "Netzwerk",
  "rail.routing": "Routing",
  "rail.security": "Sicherheit",
  "rail.vpn": "VPN",
  "rail.services": "Dienste",
  "rail.system": "System",
  "rail.logs": "Protokolle & Diagnose",

  "easy.publish": "Dienste veröffentlichen",
  "easy.publishSub":
    "Konfigurierte Server anzeigen. Zum Bearbeiten den Dienst öffnen.",
  "easy.readCatalog": "Server werden geladen…",
  "easy.catalogError": "Katalog nicht verfügbar",
  "easy.open": "Öffnen",
  "easy.gateway": "Gateway",
  "easy.uplinks": "Uplinks",
  "easy.interface": "Schnittstelle",
  "easy.address": "Adresse",
  "easy.state": "Status",
  "easy.networks": "Netzwerke",
  "easy.readNet": "Netzwerkstatus wird geladen",
  "easy.readInfo": "Routerdaten werden abgerufen.",
  "easy.noRouter": "Router nicht erreichbar",
  "easy.unread": "Netzwerkstatus nicht verfügbar.",
  "easy.full": "Im Vollmodus konfigurieren",
  "easy.wifiMissing": "WLAN-Status nicht verfügbar",
  "easy.wifiInfo": "Netzwerkeinstellungen im Vollmodus prüfen.",
  "easy.noWan": "Keine Uplinks",
  "easy.wanInfo": "Internetanschluss prüfen.",
  "easy.withAddr": "Mit Adressen",
  "easy.defaultVia": "Standardroute über",
  "easy.up": "Aktiv",
  "easy.down": "Inaktiv",
  "label.Server": "Server",
  "label.Id": "ID",
  "label.State": "Status",
  "label.Interface": "Schnittstelle",
  "label.Source": "Quelle",
  "label.Result": "Ergebnis",
  "label.Target": "Ziel",
  "label.Type": "Typ",
  "label.Destination": "Ziel",
  "label.Severity": "Schweregrad",
  "label.Admin state": "Verwaltungsstatus",
  "label.Value": "Wert",
  "label.Action": "Aktion",
  "label.Component": "Komponente",
  "label.Service": "Dienst",
  "label.Protocol": "Protokoll",
  "label.Peer": "Peer",
  "label.Health": "Zustand",
  "label.Size": "Größe",
  "label.Method": "Methode",
  "label.Status": "Status",
  "label.Name": "Name",
  "label.Priority": "Priorität",
  "label.Neighbor": "Nachbar",
  "label.Port": "Port",
  "label.Address": "Adresse",
  "label.Zone": "Zone",
  "label.Scope": "Bereich",
  "label.Pool": "Pool",
  "label.Backup": "Sicherung",
  "label.Host": "Host",
  "label.Hostname": "Hostname",
  "label.Rule": "Regel",
  "label.Clients": "Clients",
  "label.Message": "Meldung",
  "label.Time": "Zeit",
  "label.Direction": "Richtung",
  "label.Latency": "Latenz",
  "label.Gateway": "Gateway",
  "label.Family": "IP-Version",
  "label.Table": "Tabelle",
  "label.Group": "Gruppe",
  "label.Class": "Klasse",
  "label.Up": "Aktiv",
  "label.Down": "Inaktiv",
  "label.Unknown": "Unbekannt",
  "label.All": "Alle",
  "label.Mode": "Modus",
  "label.Role": "Rolle",
  "label.Subnet": "Subnetz",
  "label.User": "Benutzer",
  "label.Record type": "Eintragstyp",
  "label.Policy": "Richtlinie",
  "label.Metric": "Metrik",
  "label.Index": "Index",
  "label.observed": "Erfasst",
  "label.bridges": "Brücken",
  "label.warnings": "Warnungen",
  "label.servers": "Server",
  "label.total": "Gesamt",
  "label.tables": "Tabellen",
  "label.rules": "Regeln",
  "label.objects": "Objekte",
  "label.findings": "Befunde",
  "label.routes": "Routen",
  "label.interfaces": "Schnittstellen",
  "label.uplinks": "Uplinks",
  "label.backups": "Sicherungen",
  "label.current": "Aktuell",
  "label.candidate": "Kandidat",
  "label.previous": "Vorherige",
  "label.last check": "Letzte Prüfung",
  "label.active": "Aktiv",
  "label.failed": "Fehlgeschlagen",
  "label.subscriptions": "Abonnements",
  "label.chains": "Ketten",
  "label.protocols": "Protokolle",
  "label.administratively up": "Aktiviert",
  "label.ipv4 addresses": "IPv4-Adressen",
  "label.ipv6 addresses": "IPv6-Adressen",
  "label.ipv4 subnets": "IPv4-Subnetze",
  "label.ipv6 subnets": "IPv6-Subnetze",
  "label.interfaces observed": "Erkannte Schnittstellen",
  "label.default gateway": "Standardgateway",
  "label.addresses": "Adressen",
  "label.available": "Verfügbar",
  "label.unavailable": "Nicht verfügbar",
  "label.Find an interface or address": "Schnittstelle oder Adresse suchen",
  "label.Find an interface or subnet": "Schnittstelle oder Subnetz suchen",
  "label.Find destination, gateway, or device":
    "Ziel, Gateway oder Gerät suchen",
  "label.All protocols": "Alle Protokolle",
  "label.All families": "Alle IP-Versionen",
  "label.No interfaces match this view.": "Keine passenden Schnittstellen.",
  "label.No subnets observed.": "Keine Subnetze gefunden.",
  "label.Pagination": "Seiten",
  "label.Data table": "Datentabelle",
  "label.rows": "Zeilen",
  "label.System clock": "Systemuhr",
  "label.Timezone": "Zeitzone",
  "label.now (UTC)": "Jetzt (UTC)",
  "label.synchronized": "Synchronisiert",
  "label.active, not synchronized": "Aktiv, nicht synchronisiert",
  "label.off": "Aus",
  "label.Apply time configuration": "Zeiteinstellungen",
  "label.Timezone (e.g. Europe/Berlin)": "Zeitzone, z. B. Europe/Berlin",
  "label.NTP enabled": "NTP aktivieren",
  "label.NTP servers": "NTP-Server",
  "label.NTP servers (space or comma separated, max 5)":
    "Bis zu 5 NTP-Server, mit Leerzeichen oder Komma getrennt",
  "label.Applying…": "Wird angewendet…",
  "label.Apply configuration": "Einstellungen übernehmen",
  "label.Time configuration applied by the agent.":
    "Zeiteinstellungen übernommen.",
  "label.Refused": "Abgelehnt",
  "label.Time changes persist across restarts. Check the time zone and NTP server names before applying.":
    "Die Einstellungen bleiben nach einem Neustart erhalten. Zeitzone und NTP-Server vor dem Anwenden prüfen.",
  "easy.home": "Start",
  "easy.internet": "Internet",
  "easy.wifi": "WLAN",
  "easy.devices": "Geräte",
  "easy.vpn": "VPN",
  "easy.system": "System",

  "easyHome.title": "Läuft alles?",
  "easyHome.subtitle":
    "Eine Übersicht über das Netzwerk. Wenn etwas nicht stimmt, sehen Sie es hier zuerst.",
  "easyHome.headlineLabel": "Gesamt",
  "easyHome.statusHealthy": "Alles funktioniert",
  "easyHome.statusAttention": "Manche Dinge brauchen Aufmerksamkeit",
  "easyHome.statusIncomplete": "Statusprüfung unvollständig",
  "easyHome.statusUnavailable": "Status nicht verfügbar",
  "easyHome.statusVerified": "geprüft",
  "easyHome.statusUnverified": "Prüfung ausstehend",
  "easyHome.statusInternetObserved": "Internet erreichbar",
  "easyHome.statusInternetVerified": "Internet erreichbar",
  "easyHome.statusInternetIncomplete": "Verbindung nicht verifiziert",
  "easyHome.statusInternetUnavailable": "Verbindungsprüfung nicht verfügbar",
  "easyHome.internetCard": "Internet",
  "easyHome.internetSub": "Wie dieses Gerät die Welt erreicht.",
  "easyHome.internetConfigure": "Internet einrichten",
  "easyHome.wifiCard": "WLAN",
  "easyHome.wifiSub": "Drahtlosnetze, die dieses Gerät erreichen kann.",
  "easyHome.wifiConfigure": "WLAN einrichten",
  "easyHome.wifiDetails": "Details",
  "easyHome.devicesCard": "Geräte",
  "easyHome.devicesSub": "Geräte in Ihrem Netz.",
  "easyHome.devicesOpen": "Geräte anzeigen",
  "easyHome.vpnCard": "VPN",
  "easyHome.vpnSub": "WireGuard- und Xray-Dienste auf diesem Gerät.",
  "easyHome.vpnConfigure": "VPN öffnen",
  "easyHome.systemCard": "System",
  "easyHome.systemSub": "Gesamtzustand des Geräts.",
  "easyHome.systemOpen": "Doctor öffnen",
  "easyHome.aboutTitle": "Über dieses Gerät",
  "easyHome.aboutHostname": "Hostname",
  "easyHome.aboutUptime": "Betriebszeit",
  "easyHome.aboutEnvironment": "Umgebung",
  "easyHome.aboutOs": "Betriebssystem",
  "easyHome.aboutKernel": "Kernel",
  "easyHome.aboutArchitecture": "Architektur",
  "easyHome.aboutObserved": "Beobachtet",
  "easyHome.details": "Details",
  "easyHome.unknownValue": "—",

  /* Easy Care */
  "easyCare.title": "Pflege & Wiederherstellung",
  "easyCare.subtitle":
    "Was Doctor sieht und welche Schaltflächen Sie drücken können, wenn etwas nicht stimmt.",
  "easyCare.apiReachable": "API erreichbar",
  "easyCare.apiUnreachable": "API nicht erreichbar",
  "easyCare.findingsCount": "Befunde",
  "easyCare.doctorEmptyTitle": "Keine aktuellen Doctor-Befunde",
  "easyCare.doctorEmptyBody":
    "Doctor hat einen leeren Bericht zurückgegeben. Verifizierter Systemzustand erfordert zusätzliche Nachweise, die wir derzeit nicht haben.",
  "easyCare.doctorEmptyAction": "Doctor im Vollmodus öffnen",
  "easyCare.doctorUnavailableTitle": "Doctor-Status nicht verfügbar",
  "easyCare.doctorUnavailableBody":
    "Wir konnten Doctor nicht erreichen. Das ist nicht dasselbe wie \u201ekeine Befunde\u201c \u2014 wir können nichts bestätigen, bis Doctor antwortet.",
  "easyCare.doctorUnavailableAction": "Wiederholen",
  "easyCare.findingOpenAction": "Doctor öffnen",
  "easyCare.doctorLoadingTitle": "Doctor wird geprüft …",
  "easyCare.doctorLoadingBody":
    "Doctor hat noch nicht geantwortet. Wir warten auf den ersten Bericht — das ist nicht dasselbe wie \u201ekeine Befunde\u201c.",

  "sys.title": "Systemübersicht",
  "sys.subtitle": "Was läuft, was stört, was wartet noch.",
  "sys.headline": "Gesamt",
  "sys.headlineDescription":
    "Eine klare Aussage zum Gerät, abgeleitet aus Beobachtung und Doctor.",
  "sys.sectionHeadline": "Ressourcen im Überblick",
  "sys.sectionHeadlineSub":
    "Live-Signale aus dem System, auf Abruf aktualisiert.",
  "sys.cards": "Ressourcenkarten",
  "sys.cardCpu": "CPU",
  "sys.cardMemory": "Speicher",
  "sys.cardStorage": "Speicherplatz",
  "sys.cardInterfaces": "Schnittstellen",
  "sys.cardRoutes": "Routen",
  "sys.cardUptime": "Laufzeit",
  "sys.cardDns": "DNS",
  "sys.cardClock": "Uhr",
  "sys.identity": "Identität",
  "sys.identitySub": "Wie sich dieses Gerät darstellt.",
  "sys.storage": "Speicher",
  "sys.storageSub": "Eingehängte Dateisysteme.",
  "sys.cores": "logische Kerne",
  "sys.percentUsed": "in Benutzung",
  "sys.coresFormat": (n: number) => `${n} Kerne`,
  "sys.observationUnknown": "Unbekannt — keine aktuelle Beobachtung",
  "sys.percentFormat": (pct: number) => `${pct}% in Benutzung`,
  "sys.uptimeDaysHours": (d: number, h: number) =>
    `${d} T ${h} Std seit dem letzten Start`,
  "sys.uptimeHours": (h: number) => `${h} Std seit dem letzten Start`,
  "sys.uptimeMinutes": (m: number) => `${m} Min seit dem letzten Start`,
  "sys.recentFindings": "Aktuelle Befunde",
  "sys.noCurrentFindings": "Derzeit sind keine Befunde verfügbar.",
  "sys.dataStale":
    "Statusprüfung unvollständig — Beobachtung kann veraltet sein.",
  "sys.recentIncidents": "Aktuelle Vorfälle",
  "sys.noIncidents": "Keine aktuellen Vorfälle.",
  "sys.loading": "Lädt…",
  "sys.error": "Etwas ist schiefgelaufen.",
  "sys.contractMissing": "API-Vertrag nicht implementiert.",

  "pageWan.findUplink": "Uplink suchen",
  "pageWan.defaultGateway": "Standard-Gateway:",
  "pageWan.via": "über",
  "pageWan.noMatch": "Keine Uplinks für diese Ansicht.",
  "pageWan.noUplinks": "Keine Uplinks konfiguriert.",
  "pageWan.failoverOrder": "Failover-Reihenfolge",
  "pageWan.colInterface": "Schnittstelle",
  "pageWan.colUplink": "Uplink",
  "pageWan.colState": "Status",
  "pageWan.colRole": "Rolle",
  "pageWan.colHealth": "Zustand",
  "pageWan.colIPv4": "IPv4",
  "pageWan.colIPv6": "IPv6",
  "pageWan.colMTU": "MTU",
  "pageMultiwan.topology": "Failover-Topologie",
  "pageMultiwan.edit": "Topologie bearbeiten",
  "pageMultiwan.save": "Topologie speichern",
  "pageMultiwan.cancel": "Abbrechen",
  "pageMultiwan.strategy": "Strategie",
  "pageMultiwan.primary": "Primäres Mitglied",
  "pageMultiwan.intervalSeconds": "Sondenintervall (s)",
  "pageMultiwan.table": "Routentabelle",
  "pageMultiwan.selector": "Verkehrsselektor (Quell-CIDR)",
  "pageMultiwan.members": "Mitglieder",
  "pageMultiwan.probes": "Gesundheitssonden",
  "pageMultiwan.addMember": "Mitglied hinzufügen",
  "pageMultiwan.addProbe": "Sonde hinzufügen",
  "pageMultiwan.remove": "Entfernen",
  "pageMultiwan.selections": "Aktuelle Auswahl",
  "pageMultiwan.health": "Mitgliedsgesundheit",
  "pageMultiwan.savedOk": "Topologie gespeichert und dauerhaft geschrieben.",
  "pageMultiwan.runtimeUnavailable":
    "Monitoring ist verfügbar. Routenänderungen benötigen einen qualifizierten privilegierten Launcher und Safe Apply; die Bearbeitung ist in dieser Vorschau nicht verfügbar.",
  "pageMultiwan.saveFailed":
    "Speichern fehlgeschlagen. Es wurde nichts geändert.",
  "pageMultiwan.confirmReplace":
    "Die gesamte Multi-WAN-Topologie ersetzen? Die vorherige Topologie wird erst nach Bestätigung des Backends überschrieben.",
  "pageMultiwan.noGroups": "Keine Failover-Gruppen konfiguriert.",
  "pageMultiwan.colMember": "Mitglied",
  "pageMultiwan.colInterface": "Schnittstelle",
  "pageMultiwan.colGateway": "Gateway",
  "pageMultiwan.colWeight": "Gewicht",
  "pageMultiwan.colTarget": "Sondenziel",
  "pageMultiwan.colMethod": "Methode",
  "pageMultiwan.colBoundTo": "Gebunden an",
  "pageMultiwan.colReason": "Grund",
  "pageMultiwan.colSelected": "Ausgewählt",
  "pageMultiwan.colLoss": "Verlust",
  "pageMultiwan.colRtt": "RTT",
  "pageCapabilities.title": "Hardware und Fähigkeiten",
  "pageCapabilities.subtitle":
    "Was diese Maschine wirklich kann — beobachtet, nicht behauptet.",
  "pageCapabilities.colFeature": "Fähigkeit",
  "pageCapabilities.colState": "Zustand",
  "pageCapabilities.colDetail": "Details",
  "pageCapabilities.available": "Verfügbar",
  "pageCapabilities.unavailable": "Nicht verfügbar",
  "pageCapabilities.architecture": "Architektur",
  "pageCapabilities.kernel": "Kernel",
  "pageCapabilities.ipv6": "IPv6",
  "pageCapabilities.firewallEngine": "Firewall-Engine (nftables)",
  "pageCapabilities.wireless": "Funknetz",
  "pageCapabilities.cellular": "Mobilfunk (ModemManager)",
  "pageCapabilities.storage": "Agent-Zustandsspeicher",
  "pageCapabilities.binaries": "Erforderliche Binaries",
  "pageCapabilities.storageFree": "frei",
  "pageCapabilities.readonlyFs": "schreibgeschütztes Dateisystem",
  "pageCapabilities.loadFailed":
    "Fähigkeiten sind auf diesem Host nicht verfügbar.",

  "actionbar.idleAllGood": "Keine ausstehenden Änderungen",
  "actionbar.idleQuiet": "Ruhig · nichts anzuwenden",
  "actionbar.idleStale":
    "Statusprüfung unvollständig · Beobachtung kann veraltet sein",
  "actionbar.pending": (n: number) =>
    `${n} Änderung${n === 1 ? "" : "en"} wartet${n === 1 ? "" : "en"} auf Anwendung`,
  "actionbar.apply": "Prüfen & Anwenden",
  "actionbar.discard": "Alle verwerfen",
  "actionbar.applying": "Wird angewendet…",
  "actionbar.confirmRequired": (s: number) =>
    `Bestätigung erforderlich · automatisches Rollback in ${s}s`,
  "actionbar.confirm": "Bestätigen",
  "actionbar.rollback": "Rollback",
  "actionbar.failed": "Anwendung fehlgeschlagen",
  "actionbar.failedRecovery": "Wiederherstellung öffnen",

  "health.healthy": "Gesund",
  "health.needsAttention": "Aufmerksamkeit nötig",
  "health.statusIncomplete": "Status unvollständig",
  "health.observationUntrusted": "Beobachtung möglicherweise veraltet",
  "health.unavailable": "Nicht verfügbar",
  "health.observationFresh": "Beobachtung aktuell",
  "health.observationStale": "Beobachtung veraltet",
  "health.observationNone": "Keine Beobachtung",

  "search.headingPages": "Seiten",
  "search.headingObjects": "Geräte & Adressen",
  "search.headingSections": "Bereiche",
  "search.headingActions": "Aktionen",
  "search.placeholder": "Seiten und Hilfe suchen",
  "search.openHint": "Schließen · Esc",
  "search.empty": "Keine Treffer",
  "search.emptyHint":
    "Versuchen Sie einen anderen Namen, eine andere Rolle oder einen anderen Bereich.",
  "search.tooShort": "Weiter tippen",
  "search.tooShortHint": "Mindestens zwei Zeichen eingeben.",
  "search.resultsHint": (n: number) =>
    `${n} Treffer · ↵ zum Öffnen · ↑↓ zum Navigieren`,

  "empty.wireguardPeers.title": "Noch keine Peers",
  "empty.wireguardPeers.body":
    "WireGuard-Peers ermöglichen anderen Geräten, diesem Netz sicher beizutreten. Erstellen Sie einen Peer, um Schlüssel und Konfiguration auszugeben.",
  "empty.wireguardPeers.action": "WireGuard-Peer hinzufügen",
  "empty.firewallRules.title": "Keine individuellen Firewall-Regeln",
  "empty.firewallRules.body":
    "Der Verkehr folgt der Standardrichtlinie. Fügen Sie eine Regel hinzu, um Datenflüsse zu erlauben, abzulehnen oder zu blockieren.",
  "empty.firewallRules.action": "Firewall-Regel erstellen",
  "empty.dhcpLeases.title": "Noch hat kein Gerät eine Adresse angefordert",
  "empty.dhcpLeases.body":
    "Im aktuellen Beobachtungsfenster hat kein Client eine Adresse erhalten.",
  "empty.dhcpLeases.action": "DHCP-Bereiche anzeigen",
  "empty.xray.title": "Keine Xray-Profile",
  "empty.xray.body": "Erstellen Sie ein Profil, um Client-Zugang auszustellen.",
  "empty.xray.action": "Xray-Profil erstellen",
  "empty.sites.title": "Keine Replikationsstandorte",
  "empty.sites.body":
    "Standorte verbinden dieses Gerät mit anderen DuckOS-Installationen, damit Konfiguration und Zustand zusammen reisen.",
  "empty.sites.action": "Standort hinzufügen",
  "empty.vpn.title": "Kein VPN eingerichtet",
  "empty.vpn.body":
    "Richten Sie WireGuard oder Xray ein, um dieses Gerät für ein entferntes Netz oder für entfernte Clients zu öffnen.",
  "empty.interfaces.title": "Keine Schnittstellen",
  "empty.interfaces.body":
    "Aktuell sind keine Schnittstellen sichtbar. Prüfen Sie, dass der Kernel mindestens ein Gerät meldet.",
  "empty.routes.title": "Keine Routen",
  "empty.routes.body":
    "Routen erscheinen hier, sobald der Kernel sie gelernt hat.",
  "empty.routes.action": "Erstes Objekt anlegen",
  "empty.dns.title": "Keine DNS-Konfiguration",
  "empty.dns.body":
    "Fügen Sie einen Resolver hinzu, damit dieses Gerät weiß, wohin DNS-Anfragen gehen.",
  "empty.dns.action": "DNS-Zone hinzufügen",
  "empty.interfaces.action": "Schnittstelle hinzufügen",
  "empty.services.title": "Keine Dienste",
  "empty.services.body":
    "Derzeit sind keine Dienste aufgeführt. Neue Dienste erscheinen nach dem ersten Beobachtungszyklus.",
  "empty.generic.title": "Hier ist noch nichts",
  "empty.generic.body":
    "Diese Ansicht ist gerade leer. Sobald die zugehörige Funktion konfiguriert ist, erscheinen hier Einträge.",
  "empty.generic.action": "Erstes Objekt anlegen",

  "inspector.tabs.what": "Was ist das?",
  "inspector.tabs.why": "Wozu dient es?",
  "inspector.tabs.risk": "Was passiert, wenn ich es ändere?",
  "inspector.tabs.example": "Beispiel",
  "inspector.openCTA": "Hilfe zur Seite öffnen",
  "inspector.technicalDetails": "Technische Details",
  "inspector.noObjectSelected":
    "Wählen Sie eine Zeile aus, um Details anzuzeigen.",
  "inspector.kind": "Typ",
  "inspector.snapshot": "Schnappschuss",
  "inspector.objectId": "Objekt-ID",

  /* Per-domain Inspector copy */
  "inspector.domain.network.interface.what":
    "Schnittstellen sind die physischen und virtuellen Netzwerkverbindungen dieses Routers — LAN, WAN, Bridges, VLANs, Tunnel.",
  "inspector.domain.network.interface.why":
    "Aktive Verbindungen durchsehen. Hier prüfen Sie, ob ein Port administrativ aktiv ist und welche IPv4/IPv6-Adressen ihm zugewiesen sind.",
  "inspector.domain.network.interface.risk":
    "Lesen ist immer sicher. Bearbeitungen können die Schnittstellenliste ändern und aktive Sitzungen trennen.",
  "inspector.domain.network.interface.example":
    "eth0 — der WAN-Uplink — wird als administrativ aktiv angezeigt, mit einer IPv4- und einer IPv6-Adresse vom Provider.",

  "inspector.domain.network.address.what":
    "Eine IP-Adresse ist an eine bestimmte Schnittstelle gebunden. Zusammen mit der Präfixlänge definiert sie das Subnetz.",
  "inspector.domain.network.address.why":
    "Hier sehen Sie, welche Schnittstelle eine IP besitzt, wie lang das Präfix ist und ob die Adresse erreichbar ist.",
  "inspector.domain.network.address.risk":
    "Lesen ist sicher. Bearbeitungen können Adressen zwischen Schnittstellen verschieben und aktive Sitzungen stören.",
  "inspector.domain.network.address.example":
    "192.0.2.1/24 auf eth0 gehört zur LAN-Bridge, 203.0.113.4/32 auf eth1 ist die vom Provider zugewiesene WAN-Adresse.",

  "inspector.domain.network.firewall.rule.what":
    "Firewall-Regeln legen fest, welcher Verkehr zwischen Netzen erlaubt, abgelehnt oder verworfen wird. Regeln werden in der Reihenfolge geprüft, bis eine passt.",
  "inspector.domain.network.firewall.rule.why":
    "Ergänzen Sie die Standardrichtlinie um Ausnahmen — etwa um einen Dienst im LAN freizugeben oder ein Ziel zu sperren.",
  "inspector.domain.network.firewall.rule.risk":
    "Falsche Regeln können Sie aussperren oder Dienste im Internet freigeben. Änderungen laufen über Safe Apply.",
  "inspector.domain.network.firewall.rule.example":
    "Erlauben Sie TCP 443 vom LAN zu einem internen Host, damit das Heim-Dashboard vom Telefon im WLAN erreichbar ist.",

  "inspector.domain.network.firewall.set.what":
    "Firewall-Sets sind wiederverwendbare Gruppen aus Adressen, Ports oder Schnittstellen, auf die Regeln mit Namen verweisen.",
  "inspector.domain.network.firewall.set.why":
    "Sets einmal anlegen und in vielen Regeln referenzieren — so bleibt die Richtlinie lesbar und ein Edit wirkt überall.",
  "inspector.domain.network.firewall.set.risk":
    "Umbenennen oder Löschen eines Sets kann jede Regel brechen, die darauf verweist.",
  "inspector.domain.network.firewall.set.example":
    "Das Set «guest-clients» enthält alle Adressen der Gast-Bridge — eine Regel gewährt Gästen ausschließlich Internetzugang.",

  "inspector.domain.network.lease.what":
    "Ein DHCP-Lease ist die temporäre Bindung zwischen MAC- und IP-Adresse, die der DHCP-Server vergeben hat.",
  "inspector.domain.network.lease.why":
    "Sehen Sie, welche Geräte eine Adresse erhalten haben, wann der Lease abläuft und aus welchem Bereich er stammt.",
  "inspector.domain.network.lease.risk":
    "Lesen ist sicher. Das manuelle Entfernen eines Leases erzwingt eine Erneuerung beim nächsten Kontakt.",
  "inspector.domain.network.lease.example":
    "Phone-on-wifi — 192.168.1.42 — Lease 12 Stunden gültig aus dem Heim-Bereich.",

  "inspector.domain.wireguard.server.what":
    "Ein WireGuard-Server ist die öffentliche Seite des VPN — er hört auf einem UDP-Port und nimmt Peers entgegen.",
  "inspector.domain.wireguard.server.why":
    "Richten Sie einen Server ein, um das LAN freizugeben, den gesamten Clientverkehr umzuleiten oder zwei Standorte zu verbinden.",
  "inspector.domain.wireguard.server.risk":
    "Falscher Port oder Schlüssel verhindert Peer-Verbindungen. Schlüsseländerungen machen alle Peer-Konfigurationen ungültig.",
  "inspector.domain.wireguard.server.example":
    "Server «home-vpn» hört auf UDP 51820 im Tunnel 10.66.0.0/24 und leitet den gesamten Peer-Verkehr durch das WAN.",

  "inspector.domain.wireguard.peer.what":
    "Ein WireGuard-Peer ist ein einzelner Client oder entfernter Standort, der sich mit einem WireGuard-Server dieses Routers verbindet.",
  "inspector.domain.wireguard.peer.why":
    "Pro Gerät oder Standort im VPN einen Peer anlegen. Jeder Peer erhält ein eigenes Schlüsselpaar und eine Tunneladresse.",
  "inspector.domain.wireguard.peer.risk":
    "Löschen trennt das Gerät sofort vom VPN. Der öffentliche Schlüssel des Peers ist danach nicht wiederherstellbar.",
  "inspector.domain.wireguard.peer.example":
    "Peer «alice-laptop» verbindet sich vom Telefon im Roaming und bekommt die feste Tunneladresse 10.66.0.2.",

  "inspector.domain.xray.server.what":
    "Ein Xray-Server ist ein Proxy-Endpunkt auf diesem Router, der den Verkehr konfigurierter Benutzer weiterleitet.",
  "inspector.domain.xray.server.why":
    "Richten Sie einen Xray-Server ein, wenn Benutzer über diesen Router mit einem bestimmten Protokoll und Port ins Internet gehen sollen.",
  "inspector.domain.xray.server.risk":
    "Falscher Transport oder falsche Anmeldedaten verhindern Verbindungen für alle Benutzer. Die Protokollwahl beeinflusst die Client-Kompatibilität.",
  "inspector.domain.xray.server.example":
    "Server «edge-1» nimmt VLESS+Reality auf TCP 443 an und leitet Benutzerverkehr ins WAN.",

  "inspector.domain.xray.user.what":
    "Ein Xray-Benutzer ist ein autorisierter Client eines Xray-Servers. Jeder Benutzer hat eine Identität (UUID), Verschlüsselung und Limits.",
  "inspector.domain.xray.user.why":
    "Pro Person oder Gerät einen Benutzer anlegen. Benutzer erhalten eine Verbindungszeichenkette oder einen Link für ihren Client.",
  "inspector.domain.xray.user.risk":
    "Löschen entzieht den Zugang sofort. Gelöschte Benutzer sind ohne vorherigen Export der Anmeldedaten nicht wiederherstellbar.",
  "inspector.domain.xray.user.example":
    "Benutzer «family-phone» nutzt UUID-Authentifizierung mit Flow «xtls-rprx-vision» und 100 GiB pro Monat.",

  "inspector.domain.dns.zone.what":
    "Eine DNS-Zone ist ein Namensraum-Bereich, für den dieser Router autoritativ ist — etwa die lokale Heimzone.",
  "inspector.domain.dns.zone.why":
    "Sehen Sie, welche Zonen existieren, welche Einträge sie enthalten und welche Server sie ausliefern.",
  "inspector.domain.dns.zone.risk":
    "Lesen ist sicher. Zonenänderungen können beeinflussen, wie Namen im LAN aufgelöst werden.",
  "inspector.domain.dns.zone.example":
    "Zone «home.lan» liefert Einträge für jedes LAN-Gerät und leitet unbekannte Namen an die Upstream-Resolver weiter.",

  "inspector.domain.dhcp.subnet.what":
    "Eine DHCP-Subnetz legt Adresspool und Parameter (Gateway, DNS, Lease-Zeit) fest, die Clients in einem Segment erhalten.",
  "inspector.domain.dhcp.subnet.why":
    "Pro LAN-Segment ein DHCP-Subnetz anlegen. Es definiert den Bereich, aus dem der Server Adressen vergeben darf.",
  "inspector.domain.dhcp.subnet.risk":
    "Falsche Gateway- oder DNS-Werte können Clients vom Internet oder von der lokalen Namensauflösung abschneiden.",
  "inspector.domain.dhcp.subnet.example":
    "Subnetz «lan-home» vergibt 192.168.1.100–192.168.1.250 mit 24-Stunden-Lease; Gateway und DNS sind der Router selbst.",

  "inspector.domain.route.map.what":
    "Eine Route Map gleicht Routing-Attribute ab und schreibt sie um — etwa um die Local Preference eines Präfixes für einen BGP-Peer zu setzen.",
  "inspector.domain.route.map.why":
    "Wird in BGP und Policy Routing verwendet. Erstellen Sie eine Route Map, wenn Sie akzeptierte, announced oder geänderte Routen steuern möchten.",
  "inspector.domain.route.map.risk":
    "Eine Route Map mit leerem «permit» kann ungewollt alle Präfixe durchlassen. Immer ein explizites deny oder match ergänzen.",
  "inspector.domain.route.map.example":
    "Map «set-localpref-200» matcht die Prefix-Liste «customer-routes» und hebt die Local Preference akzeptierter Routen auf 200.",

  "inspector.domain.bgp.peer.what":
    "Ein BGP-Peer ist ein benachbarter Router, mit dem dieser Router Routing-Informationen austauscht.",
  "inspector.domain.bgp.peer.why":
    "Richten Sie einen Peer ein, um Routen von einem Upstream zu lernen oder eigene Präfixe zu announced.",
  "inspector.domain.bgp.peer.risk":
    "Ein falsch konfigurierter Peer kann flapen oder ungewollte Präfixe announced. ASN, Hold Time und Authentifizierung müssen übereinstimmen.",
  "inspector.domain.bgp.peer.example":
    "Peer «upstream-A» verbindet sich zu ASN 64500 über TCP 179 mit BGP-MD5-Authentifizierung und announced 203.0.113.0/24.",

  "inspector.domain.ospf.area.what":
    "Eine OSPF-Area ist eine logische Gruppe von Routern und Links innerhalb eines OSPF-Autonomen Systems.",
  "inspector.domain.ospf.area.why":
    "Verschaffen Sie sich einen Überblick über die Area-Topologie und die beteiligten Router.",
  "inspector.domain.ospf.area.risk":
    "Fehler in der Area-Konfiguration können Intra-Area-Routing unterbrechen. Standardmäßig nur lesend.",
  "inspector.domain.ospf.area.example":
    "Area 0.0.0.0 (Backbone) verbindet diesen Router mit dem übrigen Standortnetz.",

  "inspector.domain.qos.class.what":
    "Eine QoS-Klasse gruppiert Verkehr, der gleich behandelt werden soll — etwa Sprachverkehr mit niedriger Latenz.",
  "inspector.domain.qos.class.why":
    "Pro Verkehrstyp eine Klasse definieren und Queuing, Shaping oder Policing zuweisen.",
  "inspector.domain.qos.class.risk":
    "Änderungen an einer Klasse wirken auf alle zugeordneten Flows. Eine falsche Klasse kann anderen Verkehr aushungern.",
  "inspector.domain.qos.class.example":
    "Klasse «voice» matched UDP 5060 und 10000–20000 und liegt in einer Priority Queue.",

  "inspector.domain.page.network":
    "Alle aktiven Schnittstellen dieses Routers ansehen. Lesezugriff; vollständige Konfiguration in den Unterseiten.",
  "inspector.domain.page.wan":
    "Upstream-Verbindungen zum Provider verwalten. Nur bearbeiten, wenn Sie die neuen Werte verstehen — Änderungen laufen über Safe Apply.",
  "inspector.domain.page.lan":
    "Lokale Netze und verbundene Clients konfigurieren. Änderungen können WLAN-Clients kurz trennen.",
  "inspector.domain.page.routes":
    "Routingtabelle und BGP-Sitzungen einsehen und bearbeiten. Lesezugriff; Route-Map-Änderungen wirken sofort.",
  "inspector.domain.page.firewall":
    "Eigene Firewall-Regeln leben hier. Die Standardrichtlinie greift, bis eine explizite Regel passt.",
  "inspector.domain.page.dns":
    "Sehen Sie, welche Zonen dieser Router bedient und an welche Upstream-Resolver er weiterleitet.",
  "inspector.domain.page.dhcp":
    "Aktive Leases und konfigurierte Subnetze. Ein Lease zu entfernen erzwingt eine Erneuerung beim nächsten Kontakt.",
  "inspector.domain.page.services":
    "Laufzeitstatus jeder Subsystem: lauschende Sockets, Prozesszustand, letzter Fehler. Änderungen laufen über Safe Apply.",

  /* Legacy chrome strings */
  "chrome.filter": "Filter",
  "chrome.typeToFilter": "Tippen, um zu filtern…",
  "chrome.allAvailability": "Alle",
  "chrome.availableOnly": "Verfügbar",
  "chrome.nonAvailable": "Nicht verfügbar",
  "chrome.availability": "Verfügbarkeit",
  "chrome.create": "Anlegen",
  "chrome.edit": "Bearbeiten",
  "chrome.delete": "Löschen",
  "chrome.actions": "Aktionen",
  "chrome.ofTotal": (n: number, total: number) => `${n} von ${total}`,
  "chrome.technicalDetails": "Technische Details",
  "chrome.collectionSnapshot": "Interner Schnappschuss",
  "chrome.emptyKind": "Hier ist noch nichts.",
  "chrome.total": "Gesamt",
  "chrome.active": "Aktiv",
  "chrome.issues": "Probleme",

  "v4.allTechnicalColumns": "Technische Spalten anzeigen",
  "v4.hideTechnicalColumns": "Technische Spalten verbergen",
  "v4.emptyFor": "Keine Einträge für diese Ansicht.",
  "v4.viewFull": "Im Vollmodus öffnen",
  "v4.refresh": "Aktualisieren",
  "v4.copyAction": "Kopieren",
  "v4.copied": "Kopiert",
  "v4.since": "seit",
  "v4.units.bytes": (n: number) => formatBytes(n),
  "v4.units.percent": (n: number) => `${Math.round(n)}%`,

  /* Speed Lab (P090) */
  "speedlab.title": "Duck Speed Lab",
  "speedlab.subtitle":
    "Begrenzte Latenz-, HTTP- und Durchsatz-Messungen gegen eine Allow-list. Jede Messung wird im Agenten isoliert ausgeführt.",
  "speedlab.newProbe": "Neue Messung",
  "speedlab.kind": "Messtyp",
  "speedlab.kindLatency": "Latenz (TCP-Handshake-RTT)",
  "speedlab.kindHttp": "HTTP (HEAD-RTT)",
  "speedlab.kindThroughput": "Durchsatz (HTTP-GET-Body)",
  "speedlab.host": "Host",
  "speedlab.port": "Port",
  "speedlab.url": "URL",
  "speedlab.duration": "Dauer (Sekunden, 1–30)",
  "speedlab.samples": "Sample-Limit (1–1024)",
  "speedlab.label": "Bezeichnung (optional)",
  "speedlab.start": "Start",
  "speedlab.cancel": "Abbrechen",
  "speedlab.state": "Zustand",
  "speedlab.stateIdle": "Bereit",
  "speedlab.stateRunning": "Läuft",
  "speedlab.stateCompleted": "Abgeschlossen",
  "speedlab.stateFailed": "Fehlgeschlagen",
  "speedlab.stateCancelled": "Abgebrochen",
  "speedlab.results": "Ergebnisse",
  "speedlab.resultSamples": "Samples",
  "speedlab.resultMin": "Min",
  "speedlab.resultAvg": "Mittel",
  "speedlab.resultMax": "Max",
  "speedlab.resultP50": "p50",
  "speedlab.resultP95": "p95",
  "speedlab.resultP99": "p99",
  "speedlab.resultBytes": "Übertragene Bytes",
  "speedlab.resultSeconds": "Dauer (Sekunden)",
  "speedlab.resultBps": "Durchsatz (Bytes/s)",
  "speedlab.resultMbps": "Durchsatz (Mbit/s)",
  "speedlab.caveat":
    "Das ist der Durchsatz zum konfigurierten Ziel, nicht die Internet-Bandbreite.",
  "speedlab.emptyState": "Messung konfigurieren und Start drücken.",
  "speedlab.colMetric": "Metrik",
  "speedlab.colValue": "Wert",
  "speedlab.colCaveat": "Hinweis",
  "speedlab.invalidUrl": "URL muss mit http:// oder https:// beginnen",
  "speedlab.hostRequired": "Host ist für Latenz-Messungen erforderlich",
  "speedlab.portRequired": "Port ist für Latenz-Messungen erforderlich",
  "speedlab.probeId": "Messung",
  "speedlab.startedAt": "gestartet",
  "speedlab.finishedAt": "beendet",
  "speedlab.notPing": "TCP-Handshake-RTT ist kein ICMP-Ping.",

  /* UPnP / NAT-PMP / PCP / Wake (P065) */
  "upnp.title": "Service-Erkennung",
  "upnp.subtitle":
    "Dynamische Portfreigaben und Wake-on-LAN. Standardmäßig deaktiviert. Nur auf vertrauenswürdigem LAN/VLAN aktivieren.",
  "upnp.serviceStatus": "Dienststatus",
  "upnp.protocolUpnp": "UPnP IGD",
  "upnp.protocolNatpmp": "NAT-PMP",
  "upnp.protocolPcp": "PCP",
  "upnp.protocolWake": "Wake-on-LAN",
  "upnp.serviceOff": "Deaktiviert",
  "upnp.serviceOn": "Aktiviert",
  "upnp.trustedNetworks": "Vertrauenswürdige Netzwerke",
  "upnp.activeMappings": "Aktive dynamische Freigaben",
  "upnp.wakeAction": "Gerät aufwecken",
  "upnp.enable": "Aktivieren",
  "upnp.disable": "Deaktivieren",
  "upnp.revoke": "Zurückziehen",
  "upnp.wake": "Aufwecken",
  "upnp.wakeMac": "Ziel-MAC",
  "upnp.wakeNetwork": "Netzwerkschnittstelle",
  "upnp.wakeSent": "Paket gesendet",
  "upnp.warning":
    "Dynamische Portfreigaben sind standardmäßig deaktiviert und nur auf vertrauenswürdigen LANs zu aktivieren.",
  "upnp.mappingProtocol": "Protokoll",
  "upnp.mappingClient": "Client",
  "upnp.mappingExternalPort": "Externer Port",
  "upnp.mappingInternal": "Internes Ziel",
  "upnp.mappingAge": "Alter",
  "upnp.mappingExpires": "Läuft ab",
  "upnp.mappingSource": "Quelle",
  "upnp.protocolsLabel": "Aktivierte Protokolle",
  "upnp.ttlLabel": "Mapping-TTL (Sekunden)",
  "upnp.allowListLabel": "Erlaubte Clients (CIDR)",
  "upnp.runtimeState": "Laufzeit-Zustand",
  "upnp.disabledByChoice": "Vom der Operator deaktiviert — kein Fehler.",
  "upnp.noMappings": "Keine aktiven Freigaben in diesem Netz.",
  "upnp.macInvalid":
    "MAC muss sechs hex-Oktette durch Doppelpunkt getrennt enthalten.",
  "upnp.sendWake": "Magic-Paket senden",
  "upnp.notOnline":
    "Wake bestätigt nur den Versand des Pakets, nicht dass das Gerät online ist.",
  "upnp.listenersTitle": "Protokolllistener",
  "upnp.listenersOff": "Es laufen keine Protokolllistener.",
  "upnp.listenersExternal": "Beobachtete externe Adresse",
  "upnp.listenersRequests": "Anfragen verarbeitet",
  "upnp.listenersDenied": "Anfragen abgelehnt",
  "upnp.listenersCreated": "Freigaben erstellt",
  "upnp.rejectionsTitle": "Abgelehnte Anfragen",
  "upnp.noRejections": "Keine abgelehnten Anfragen aufgezeichnet.",
};

const es: V4Bundle = {
  "state.loading.title": "Cargando",
  "state.empty.title": "Sin entradas",
  "state.error.title": "No se puede acceder al sistema",
  "state.degraded.title": "Algunos datos están desactualizados",
  "state.permission.title": "Acceso denegado",
  "state.missing-contract.title": "Datos aún no disponibles",
  "state.stale.title": "Datos desactualizados",
  "state.unsupported.title": "Función no compatible",
  "state.intentionally-disabled.title": "Función desactivada",
  "state.loading.body": "Obteniendo datos del sistema…",
  "state.empty.body": "No hay elementos para mostrar.",
  "state.error.body": "La API no responde. Compruebe los servicios de DuckOS.",
  "state.degraded.body": "No se pudieron obtener todos los datos.",
  "state.permission.body": "Su rol no permite acceder a esta vista.",
  "state.missing-contract.body":
    "La API aún no proporciona datos para esta página.",
  "state.stale.body": "Se muestran los últimos datos disponibles.",
  "state.unsupported.body": "Faltan componentes necesarios en este sistema.",
  "state.intentionally-disabled.body":
    "Un operador ha desactivado esta función.",
  "tunnels.about":
    "Aquí puede consultar el estado de los túneles externos. Use NetBird o Tailscale para configurarlos, iniciarlos o detenerlos.",
  "tunnels.installedCount": "Servicios instalados",
  "tunnels.runningCount": "Servicios en ejecución",
  "tunnels.services": "Servicios externos",
  "tunnels.none": "No se encontraron servicios externos.",
  "tunnels.interfaces": "Interfaces externas de WireGuard",
  "tunnels.noLinks": "No se encontraron interfaces externas de WireGuard.",
  "tunnels.service": "Servicio",
  "tunnels.install": "Instalación",
  "tunnels.status": "Estado",
  "tunnels.details": "Detalles",
  "tunnels.installed": "Instalado",
  "tunnels.absent": "No instalado",
  "tunnels.running": "En ejecución",
  "tunnels.stopped": "Detenido",
  "tunnels.foot":
    "Se excluyen wg0 y las interfaces con prefijo wg-. Consulte los túneles de DuckOS en WireGuard.",
  "tunnels.bad": "Estado de los túneles no disponible",
  "tunnels.badBody":
    "No se recibieron datos válidos de los túneles. Actualice la página.",

  "portal.safeApplyUnavailable":
    "Los cambios de red de invitados no están disponibles hasta conectar la aplicación con confirmación y reversión.",
  "routerProxy.protectDNS":
    "Redirigir consultas DNS de LAN a la ruta DNS seleccionada y bloquear DoT (obligatorio).",
  "routerProxy.dnsRequired":
    "Active la protección DNS antes de revisar las reglas del proxy.",
  "routerProxy.title": "Enrutamiento Xray",
  "routerProxy.description":
    "Seleccione rutas para clientes LAN y sus consultas DNS.",
  "routerProxy.scopeNotice":
    "Reglas TCP y DNS para clientes IPv4/IPv6 seleccionados. El resto del tráfico IPv6 de estas LAN se bloquea. DNS por HTTPS en el puerto 443 sigue la regla de tráfico normal y no se intercepta como DNS.",
  "routerProxy.invalidFields":
    "Revise los campos obligatorios y use una regla de dominios o de destinos.",
  "routerProxy.receiptMissing":
    "El servidor no ha confirmado la finalización. Consulte el estado actual antes de continuar.",
  "routerProxy.readback": "Configuración guardada y ejecución",
  "routerProxy.revision": "Revisión de configuración",
  "routerProxy.savedClients": "Reglas de clientes guardadas",
  "routerProxy.runtimeActive":
    "Xray está en ejecución; el destino aún no se ha verificado.",
  "routerProxy.runtimeInactive": "Xray no está en ejecución.",
  "routerProxy.unavailable":
    "Configuración no disponible: el entorno o sus permisos no admiten esta operación.",
  "routerProxy.refresh": "Actualizar desde el servidor",
  "routerProxy.udpUnavailable":
    "El reenvío UDP general no está disponible; solo se admite DNS por UDP.",
  "routerProxy.fallbackUnavailable":
    "El cambio automático a una conexión directa no está disponible.",
  "routerProxy.pending": "Esperando confirmación",
  "routerProxy.deadline": "Tiempo restante",
  "routerProxy.confirm": "Confirmar conexión",
  "routerProxy.rollback": "Revertir",
  "routerProxy.saved": "El servidor confirmó y guardó el cambio.",
  "routerProxy.outbounds": "Conexiones de salida",
  "routerProxy.id": "Identificador",
  "routerProxy.protocol": "Protocolo",
  "routerProxy.address": "Dirección IP del servidor",
  "routerProxy.port": "Puerto",
  "routerProxy.serverName": "Nombre del servidor TLS",
  "routerProxy.credential": "Referencia de credenciales",
  "routerProxy.caBundle": "Referencia de CA de confianza (opcional)",
  "routerProxy.credentialHint":
    "Formato: vaultId/revision/keyId. Cree primero las credenciales en el almacenamiento protegido. SOCKS requiere una red privada de confianza.",
  "routerProxy.addOutbound": "Añadir o reemplazar conexión",
  "routerProxy.remove": "Eliminar",
  "routerProxy.clients": "Reglas de clientes LAN",
  "routerProxy.interface": "Interfaz LAN",
  "routerProxy.sources": "Direcciones IP o CIDR de clientes",
  "routerProxy.defaultOutbound": "Ruta predeterminada",
  "routerProxy.dnsResolver": "Dirección IP del servidor DNS",
  "routerProxy.dnsOutbound": "Ruta DNS",
  "routerProxy.domains": "Regla de dominios (opcional)",
  "routerProxy.destinations": "Regla CIDR de destino (opcional)",
  "routerProxy.ruleOutbound": "Ruta de la regla",
  "routerProxy.modeFailClosed":
    "Si el túnel falla, el tráfico seleccionado se bloquea.",
  "routerProxy.addClient": "Añadir o reemplazar regla de cliente",
  "routerProxy.disableRouting": "Eliminar configuración de enrutamiento Xray",
  "routerProxy.review": "Revisar cambios",
  "routerProxy.reviewNotice":
    "El servidor validó esta configuración. Al aplicar comienza el plazo de confirmación; compruebe la conexión antes de confirmar.",
  "routerProxy.apply": "Aplicar con protección de reversión",
  "routerProxy.direct": "Directo",
  "routerProxy.block": "Bloquear",
  /* Page meta */
  "pageMeta.title": "Página",
  "pageMeta.designOnly": "Superficie de diseño",
  "pageMeta.readOnly": "Solo lectura",
  "pageMeta.configurable": "Configurable",
  "pageMeta.irreversible": "Irreversible",

  "topbar.searchOpen": "Buscar",
  "topbar.openSearchHint": "Buscar páginas y ayuda",
  "topbar.openInspector": "Ayuda de la página",
  "topbar.themeToggle": "Cambiar tema",
  "nav.openMenu": "Abrir navegación",
  "dash.internet": "Internet",
  "dash.wan": "Enlace activo",
  "dash.via": "vía",
  "dash.noDefaultRoute": "sin ruta por defecto",
  "dash.noGateway": "pasarela no observada",
  "dash.trafficNow": "Tráfico actual",
  "dash.trafficHistory": "Historial de descarga",
  "dash.cpuHistory": "Historial de CPU",
  "mon.watchdogSafe": "Modo seguro activo:",
  "mon.watchdogPersist": "Problema al persistir el estado del watchdog:",
  "wifi.capable": "Radio Wi-Fi presente",
  "wifi.notCapable": "Wi-Fi no disponible:",
  "wifi.planTitle": "Redes configuradas",
  "wifi.planEmpty": "No hay redes configuradas.",
  "wifi.colSsid": "SSID",
  "wifi.colBand": "Banda",
  "wifi.colChannel": "Canal",
  "wifi.colSecurity": "Seguridad",
  "wifi.colRuntime": "Ejecución",
  "wifi.colClients": "Clientes",
  "wifi.editPlan": "Editar red",
  "wifi.editTitle": "Plan de red",
  "wifi.savePlan": "Guardar plan",
  "wifi.cancelEdit": "Cancelar",
  "wifi.safeApplyUnavailable":
    "La activación Wi-Fi no está disponible hasta integrar la aplicación protegida y la recuperación. Guardar un plan no activa la radio.",
  "cellular.safeApplyUnavailable":
    "La activación móvil no está disponible hasta integrar la aplicación WAN protegida y la recuperación. Guardar un plan no conecta el módem.",
  "dnsEditor.errUpstream":
    "La direcci\u00f3n del resolutor debe ser IPv4/IPv6 v\u00e1lida (no 0.0.0.0).",
  "dnsEditor.errName":
    "El nombre del registro debe ser un hostname v\u00e1lido (a-z, 0-9, puntos, guiones).",
  "dnsEditor.errAddress":
    "La direcci\u00f3n del registro debe ser IPv4/IPv6 v\u00e1lida.",
  "dnsEditor.errDuplicate": "Esta entrada ya est\u00e1 en la lista.",
  "dnsEditor.errTooMany": "Se admiten como m\u00e1ximo 16 upstreams.",
  "dnsEditor.errTooManyRecords":
    "Se admiten como m\u00e1ximo 256 registros locales.",
  "dnsEditor.evUpstreams": "upstreams",
  "dnsEditor.evRecords": "registros locales",
  "dnsEditor.evPolicy": "protecci\u00f3n de fugas",
  "dnsEditor.upstreamsTitle": "Upstreams de DNS",
  "dnsEditor.upstreamsEmpty":
    "No hay upstreams configurados. El resolutor usa sus valores por defecto.",
  "dnsEditor.colUpstream": "Resolutor",
  "dnsEditor.remove": "Quitar",
  "dnsEditor.addUpstream": "A\u00f1adir upstream",
  "dnsEditor.recordsTitle": "Registros DNS locales",
  "dnsEditor.recordsEmpty":
    "Sin registros locales. Los nombres de la LAN se resuelven v\u00eda upstream.",
  "dnsEditor.colName": "Nombre",
  "dnsEditor.colAddress": "Direcci\u00f3n",
  "dnsEditor.addRecord": "A\u00f1adir registro",
  "dnsEditor.policyTitle": "Protecci\u00f3n de fugas DNS",
  "dnsEditor.policyLabel": "Pol\u00edtica",
  "dnsEditor.policyOff":
    "Apagada \u2014 los clientes pueden usar sus propios resolutores",
  "dnsEditor.policyRedirect":
    "Redirecci\u00f3n \u2014 todo el DNS de la LAN pasa por este router",
  "dnsEditor.policyHint":
    "El modo redirecci\u00f3n fuerza el DNS de la LAN al resolutor del router y bloquea DoT saliente (853). Requiere una LAN gestionada.",
  "dnsEditor.applied":
    "Cambios validados y aplicados. Confirme dentro de la ventana para consolidar.",
  "dnsEditor.confirmed":
    "Configuraci\u00f3n consolidada. La lectura refleja el nuevo estado del resolutor.",
  "dnsEditor.rolledBack":
    "Revertido. Se restaur\u00f3 el estado anterior del resolutor.",
  "dnsEditor.phasePending": "Pendiente de confirmaci\u00f3n",
  "dnsEditor.phaseFailed": "Fallo al aplicar",
  "dnsEditor.phaseApplied": "Aplicado",
  "dnsEditor.phaseRolledBack": "Revertido",
  "dnsEditor.validateApply": "Validar y aplicar",
  "dnsEditor.applying": "Aplicando\u2026",
  "dnsEditor.confirm": "Confirmar",
  "dnsEditor.windowExpired": "Ventana expirada",
  "dnsEditor.rollback": "Revertir",
  "dnsEditor.safeApplyHint":
    "Los cambios pasan por el Safe Apply can\u00f3nico: validar \u2192 aplicar \u2192 confirmar en la ventana, o reversi\u00f3n autom\u00e1tica.",
  "dnsEditor.errNotDirty": "No hay cambios que aplicar.",
  "cellular.connectAdmitted":
    "Conexión aplicada y pendiente. Sin confirmación se revierte automáticamente",
  "cellular.disconnectAdmitted":
    "Desconexión aplicada y pendiente. Confirme para hacerla duradera; revertir restaura el canal",
  "cellular.txPendingTitle": "Transacción de canal pendiente.",
  "cellular.txPendingBody":
    "El módem ejecuta la nueva intención de conexión y se revertirá automáticamente si no confirma",
  "cellular.txConfirm": "Confirmar",
  "cellular.txRollback": "Revertir",
  "cellular.txConfirmed": "Intención de conexión confirmada y consolidada.",
  "cellular.txRolledBack":
    "Intención de conexión revertida. El estado anterior del canal está restaurado.",
  "cellular.txControlFailed":
    "La transacción ya no está pendiente. Actualice el estado.",
  "cellular.simPinUnlock": "Desbloquear PIN",
  "cellular.simPukUnlock": "Desbloquear con PUK",
  "cellular.simPinPlaceholder": "PIN de la SIM",
  "cellular.simPukPlaceholder": "PUK",
  "cellular.simNewPinPlaceholder": "Nuevo PIN",
  "cellular.simUnlockAccepted":
    "Desbloqueo aceptado. La SIM se está registrando de nuevo.",
  "cellular.simUnlockRefused": "Desbloqueo rechazado.",
  "cellular.txFailed":
    "El cambio de conexión fue rechazado antes de tocar el módem. No se aplicó nada.",
  "cellular.desiredDisconnected":
    "Una intención de desconexión confirmada mantiene el canal apagado; «Conectar» lo reactiva.",
  "wifi.secretReference": "Referencia del secreto Wi-Fi (JSON)",
  "cellular.statusUnavailable":
    "El estado del módem no está disponible. Las observaciones anteriores no confirman el estado actual.",
  "wifi.apply": "Aplicar a la radio",
  "wifi.applying": "Aplicando…",
  "wifi.applyOk":
    "Solicitud procesada. Compruebe el estado observado de la radio.",
  "wifi.applyFailed":
    "Fallo al aplicar. Compruebe el error y el estado de recuperación.",
  "wifi.applyAdmitted":
    "Cambio de radio aplicado y pendiente. Sin confirmación se revierte automáticamente",
  "wifi.colBridge": "Puente LAN",
  "wifi.bridgeAuto": "Automático (único puente LAN)",
  "wifi.txPendingTitle": "Transacción de radio pendiente.",
  "wifi.txPendingBody":
    "El punto de acceso ejecuta el nuevo plan y se revertirá automáticamente si no confirma",
  "wifi.txConfirm": "Confirmar",
  "wifi.txRollback": "Revertir",
  "wifi.txConfirmed": "Cambio de radio confirmado y consolidado.",
  "wifi.txRolledBack":
    "Cambio de radio revertido. El estado anterior está restaurado.",
  "wifi.txControlFailed":
    "La transacción ya no está pendiente. Actualice el estado.",
  "wifi.txFailed":
    "El cambio de radio fue rechazado antes de tocar el entorno. No se aplicó nada.",
  "wifi.txPreflight": "Validando el plan de radio contra el hardware real…",
  "wifi.planSaved": "Plan guardado. Aplícalo a la radio para activarlo.",
  "wifi.planRejected": "El plan fue rechazado.",
  "wifi.refresh": "Actualizar",
  "wifi.passHint": "Las contraseñas salen de la bóveda al aplicar.",
  "cellular.unsupported": "Celular no disponible:",
  "cellular.stateLabel": "Conexión",
  "cellular.simLabel": "SIM",
  "cellular.simMissing": "sin SIM",
  "cellular.activeProfile": "Perfil seleccionado en el plan",
  "cellular.noActiveProfile": "Sin perfil activo",
  "cellular.planTitle": "Perfil de conexión",
  "cellular.planEmpty": "Sin perfil configurado.",
  "cellular.colName": "Nombre",
  "cellular.colRoaming": "Roaming",
  "cellular.colMetered": "Medido",
  "cellular.editPlan": "Editar perfil",
  "cellular.editTitle": "Plan de perfil",
  "cellular.savePlan": "Guardar perfil",
  "cellular.cancelEdit": "Cancelar",
  "cellular.connect": "Conectar",
  "cellular.connecting": "Conectando…",
  "cellular.connectOk": "Conectado.",
  "cellular.connectFailed": "Fallo al conectar",
  "cellular.disconnect": "Desconectar",
  "cellular.disconnecting": "Desconectando…",
  "cellular.disconnectOk": "Desconectado.",
  "cellular.disconnectFailed": "Fallo al desconectar",
  "cellular.planSaved": "Perfil guardado.",
  "cellular.planRejected": "El perfil fue rechazado.",
  "cellular.retryInfo": "Intento de reconexión",
  "cellular.retryIn": "próximo en",
  "cellular.noPinHint":
    "SIM de datos sin PIN. Desbloqueo PIN/PUK y contraseñas APN requieren argumentos secretos que el agente rechaza — configúralos fuera del sistema.",
  "cellular.no": "No",
  "cellular.yes": "Sí",
  "dash.cpu": "CPU",
  "dash.memory": "Memoria",
  "dash.download": "Descarga",
  "dash.upload": "Subida",
  "dash.memHistory": "Historial de memoria",
  "dash.uploadHistory": "Historial de subida",
  "policy.title": "Comportamiento ante fallo del VPN",
  "policy.failClosed": "FAIL CLOSED",
  "policy.failClosedHint":
    "Si la tabla del túnel está vacía o el túnel cae, los clientes reciben un unreachable inmediato. Nada se filtra al enlace directo.",
  "policy.default": "predeterminado",
  "policy.block": "BLOCK",
  "policy.blockHint":
    "Descarta en silencio los destinos seleccionados en lugar de responder. Para destinos que nunca deben caer al enlace directo.",
  "policy.fallback": "FALLBACK DIRECT",
  "policy.fallbackHint":
    "Una tabla vacía cae a la tabla de rutas principal: el tráfico continúa fuera del túnel.",
  "policy.fallbackLeak":
    "Aviso: esto permite explícitamente tráfico fuera del túnel cuando está caído. Una fuga declarada, nunca un valor por defecto silencioso.",
  "policy.whereConfigured":
    "Las reglas de política y su modo de fallo forman parte del candidato de red y cambian mediante Safe Apply (Sistema → Candidato y Safe Apply).",
  "portal.status": "Estado del portal",
  "portal.enabled": "Activado",
  "portal.disabled": "Desactivado",
  "portal.interface": "Interfaz de invitados",
  "portal.port": "Puerto del portal",
  "portal.ttl": "Duración de sesión",
  "portal.page": "Página del portal",
  "portal.listening": "escuchando",
  "portal.notListening": "sin escucha",
  "portal.lastError": "Último error",
  "portal.sessions": "Sesiones de invitados",
  "portal.noSessions": "No hay invitados autorizados.",
  "portal.colIp": "IP",
  "portal.colMac": "MAC",
  "portal.colExpires": "Caduca",
  "portal.revoke": "Revocar",
  "portal.authorizeIp": "IP del invitado a autorizar",
  "portal.authorize": "Autorizar",
  "portal.grantedOk": "Sesión concedida.",
  "portal.actionFailed": "La acción falló:",
  "portal.rooms": "Habitaciones (Hotel)",
  "portal.roomsHint":
    "Las plantillas no crean redes separadas ni revocan el acceso al registrar la salida.",
  "portal.noRooms": "Sin habitaciones configuradas.",
  "portal.colRoom": "Habitación",
  "portal.colRoomIface": "Interfaz",
  "portal.colPortal": "Portal",
  "portal.colCheckout": "Salida",
  "portal.checkout": "Eliminar plantilla",
  "portal.addRoom": "Añadir habitación",
  "portal.roomSaved": "Habitación guardada.",
  "portal.bound": "vinculado",
  "modem.unsupported": "Inventario de módems no disponible en este equipo.",
  "modem.none": "No se detectaron módems.",
  "modem.colDevice": "Dispositivo",
  "modem.colState": "Estado",
  "modem.colOperator": "Operador",
  "modem.colTech": "Tecnología",
  "modem.colSignal": "Señal",
  "modem.readonlyNote":
    "Inventario de solo lectura: el ciclo de conexión aún no está implementado.",
  "mon.memHistory": "Memoria (MB)",
  "mon.rxHistory": "Tasa de descarga",
  "mon.txHistory": "Tasa de subida",
  "mon.reliability": "Fiabilidad (watchdog)",
  "mon.watchdogOk": "watchdog activo",
  "mon.colTarget": "Objetivo",
  "mon.colHealth": "Salud",
  "mon.colRestarts": "Reinicios",
  "mon.healthy": "sano",
  "mon.unhealthy": "con fallos",
  "mon.samplesFormat": (n: number) => `${n} muestras`,
  "mon.droppedFormat": (n: number) => `${n} antiguas descartadas`,
  "dash.historyEmpty": "aún sin muestras",
  "dash.devicesUnknown": "recuento de dispositivos no disponible",
  "dash.safeMode": "Modo seguro activado.",
  "dash.safeModeHint":
    "Los reinicios automáticos están suspendidos; la recuperación la controla el operador.",
  "dash.safeModeExit": "Salir del modo seguro",
  "dash.safeModeExitConfirm": "Confirmar: salir del modo seguro",
  "dash.safeModeExitFailed": "No se pudo salir del modo seguro.",
  "dash.trafficHistoryHint": (n: number) => `${n} muestras (anillo limitado)`,
  "dash.devicesFormat": (n: number) => `${n} dispositivos DHCP`,
  "dash.lastValue": (v: number) => `último ${v}%`,
  "nav.closeMenu": "Cerrar navegación",
  "nav.collapseSidebar": "Plegar panel",
  "nav.expandSidebar": "Desplegar panel",
  "nav.safemode": "Modo seguro",
  "nav.allHealthy": "Todos los sistemas operativos",
  "nav.attention": "Requiere atención",
  "topbar.themeLight": "Apariencia clara",
  "topbar.themeSystem": "Seguir el sistema",
  "topbar.themeDark": "Apariencia oscura",
  "topbar.localeSelect": "Idioma",
  "topbar.endSession": "Cerrar sesión",
  "topbar.modeEasy": "Fácil",
  "topbar.modeFull": "Completo",

  "shell.skipToMain": "Saltar al contenido",
  "shell.primaryNav": "Navegación principal",

  "rail.network": "Red",
  "rail.routing": "Enrutamiento",
  "rail.security": "Seguridad",
  "rail.vpn": "VPN",
  "rail.services": "Servicios",
  "rail.system": "Sistema",
  "rail.logs": "Registros y diagnóstico",

  "easy.publish": "Publicar servicios",
  "easy.publishSub":
    "Consulta los servidores configurados. Abre un servicio para administrarlo.",
  "easy.readCatalog": "Cargando servidores…",
  "easy.catalogError": "Catálogo no disponible",
  "easy.open": "Abrir",
  "easy.gateway": "Puerta de enlace",
  "easy.uplinks": "Conexiones externas",
  "easy.interface": "Interfaz",
  "easy.address": "Dirección",
  "easy.state": "Estado",
  "easy.networks": "Redes",
  "easy.readNet": "Cargando estado de red",
  "easy.readInfo": "Consultando el router.",
  "easy.noRouter": "Router no disponible",
  "easy.unread": "No se pudo consultar la red.",
  "easy.full": "Configurar en modo completo",
  "easy.wifiMissing": "Estado de Wi-Fi no disponible",
  "easy.wifiInfo": "Consulta los ajustes de red en el modo completo.",
  "easy.noWan": "Sin conexiones externas",
  "easy.wanInfo": "Comprueba la conexión a Internet.",
  "easy.withAddr": "Con direcciones",
  "easy.defaultVia": "Ruta predeterminada por",
  "easy.up": "Activo",
  "easy.down": "Inactivo",
  "label.Server": "Servidor",
  "label.Id": "ID",
  "label.State": "Estado",
  "label.Interface": "Interfaz",
  "label.Source": "Origen",
  "label.Result": "Resultado",
  "label.Target": "Destino",
  "label.Type": "Tipo",
  "label.Destination": "Destino",
  "label.Severity": "Gravedad",
  "label.Admin state": "Estado administrativo",
  "label.Value": "Valor",
  "label.Action": "Acción",
  "label.Component": "Componente",
  "label.Service": "Servicio",
  "label.Protocol": "Protocolo",
  "label.Peer": "Par",
  "label.Health": "Estado",
  "label.Size": "Tamaño",
  "label.Method": "Método",
  "label.Status": "Estado",
  "label.Name": "Nombre",
  "label.Priority": "Prioridad",
  "label.Neighbor": "Vecino",
  "label.Port": "Puerto",
  "label.Address": "Dirección",
  "label.Zone": "Zona",
  "label.Scope": "Ámbito",
  "label.Pool": "Grupo",
  "label.Backup": "Copia de seguridad",
  "label.Host": "Host",
  "label.Hostname": "Nombre del host",
  "label.Rule": "Regla",
  "label.Clients": "Clientes",
  "label.Message": "Mensaje",
  "label.Time": "Hora",
  "label.Direction": "Dirección",
  "label.Latency": "Latencia",
  "label.Gateway": "Puerta de enlace",
  "label.Family": "Versión IP",
  "label.Table": "Tabla",
  "label.Group": "Grupo",
  "label.Class": "Clase",
  "label.Up": "Activo",
  "label.Down": "Inactivo",
  "label.Unknown": "Desconocido",
  "label.All": "Todos",
  "label.Mode": "Modo",
  "label.Role": "Rol",
  "label.Subnet": "Subred",
  "label.User": "Usuario",
  "label.Record type": "Tipo de registro",
  "label.Policy": "Política",
  "label.Metric": "Métrica",
  "label.Index": "Índice",
  "label.observed": "Observado",
  "label.bridges": "Puentes",
  "label.warnings": "Advertencias",
  "label.servers": "Servidores",
  "label.total": "Total",
  "label.tables": "Tablas",
  "label.rules": "Reglas",
  "label.objects": "Objetos",
  "label.findings": "Hallazgos",
  "label.routes": "Rutas",
  "label.interfaces": "Interfaces",
  "label.uplinks": "Conexiones externas",
  "label.backups": "Copias de seguridad",
  "label.current": "Actual",
  "label.candidate": "Propuesta",
  "label.previous": "Anterior",
  "label.last check": "Última revisión",
  "label.active": "Activos",
  "label.failed": "Fallidos",
  "label.subscriptions": "Suscripciones",
  "label.chains": "Cadenas",
  "label.protocols": "Protocolos",
  "label.administratively up": "Habilitadas",
  "label.ipv4 addresses": "Direcciones IPv4",
  "label.ipv6 addresses": "Direcciones IPv6",
  "label.ipv4 subnets": "Subredes IPv4",
  "label.ipv6 subnets": "Subredes IPv6",
  "label.interfaces observed": "Interfaces detectadas",
  "label.default gateway": "Puerta de enlace predeterminada",
  "label.addresses": "direcciones",
  "label.available": "Disponible",
  "label.unavailable": "No disponible",
  "label.Find an interface or address": "Buscar interfaz o dirección",
  "label.Find an interface or subnet": "Buscar interfaz o subred",
  "label.Find destination, gateway, or device":
    "Buscar destino, puerta de enlace o dispositivo",
  "label.All protocols": "Todos los protocolos",
  "label.All families": "Todas las versiones IP",
  "label.No interfaces match this view.": "No hay interfaces coincidentes.",
  "label.No subnets observed.": "No se detectaron subredes.",
  "label.Pagination": "Páginas",
  "label.Data table": "Tabla de datos",
  "label.rows": "filas",
  "label.System clock": "Reloj del sistema",
  "label.Timezone": "Zona horaria",
  "label.now (UTC)": "Ahora (UTC)",
  "label.synchronized": "Sincronizado",
  "label.active, not synchronized": "Activo, sin sincronizar",
  "label.off": "Desactivado",
  "label.Apply time configuration": "Ajustes de hora",
  "label.Timezone (e.g. Europe/Berlin)": "Zona horaria, p. ej. Europe/Madrid",
  "label.NTP enabled": "Activar NTP",
  "label.NTP servers": "Servidores NTP",
  "label.NTP servers (space or comma separated, max 5)":
    "Hasta 5 servidores NTP separados por espacios o comas",
  "label.Applying…": "Aplicando…",
  "label.Apply configuration": "Aplicar configuración",
  "label.Time configuration applied by the agent.":
    "Ajustes de hora aplicados.",
  "label.Refused": "Rechazado",
  "label.Time changes persist across restarts. Check the time zone and NTP server names before applying.":
    "Los ajustes se conservan tras reiniciar. Comprueba la zona horaria y los servidores NTP antes de aplicar.",
  "easy.home": "Inicio",
  "easy.internet": "Internet",
  "easy.wifi": "Wi-Fi",
  "easy.devices": "Dispositivos",
  "easy.vpn": "VPN",
  "easy.system": "Sistema",

  "easyHome.title": "¿Todo funciona?",
  "easyHome.subtitle":
    "Una vista de la red. Si algo no va bien, lo verá aquí primero.",
  "easyHome.headlineLabel": "Estado general",
  "easyHome.statusHealthy": "Todo funciona",
  "easyHome.statusAttention": "Algunas cosas requieren atención",
  "easyHome.statusIncomplete": "Comprobación incompleta",
  "easyHome.statusUnavailable": "Estado no disponible",
  "easyHome.statusVerified": "verificado",
  "easyHome.statusUnverified": "verificación pendiente",
  "easyHome.statusInternetObserved": "Internet disponible",
  "easyHome.statusInternetVerified": "Internet disponible",
  "easyHome.statusInternetIncomplete": "Conectividad no verificada",
  "easyHome.statusInternetUnavailable":
    "Comprobación de conectividad no disponible",
  "easyHome.internetCard": "Internet",
  "easyHome.internetSub": "Cómo este dispositivo llega al resto del mundo.",
  "easyHome.internetConfigure": "Configurar Internet",
  "easyHome.wifiCard": "Wi-Fi",
  "easyHome.wifiSub": "Redes inalámbricas que este dispositivo puede alcanzar.",
  "easyHome.wifiConfigure": "Configurar Wi-Fi",
  "easyHome.wifiDetails": "Detalles",
  "easyHome.devicesCard": "Dispositivos",
  "easyHome.devicesSub": "Dispositivos visibles en su red.",
  "easyHome.devicesOpen": "Ver dispositivos",
  "easyHome.vpnCard": "VPN",
  "easyHome.vpnSub": "Servicios WireGuard y Xray de este dispositivo.",
  "easyHome.vpnConfigure": "Abrir VPN",
  "easyHome.systemCard": "Sistema",
  "easyHome.systemSub": "Estado general del dispositivo.",
  "easyHome.systemOpen": "Abrir Doctor",
  "easyHome.aboutTitle": "Acerca de este dispositivo",
  "easyHome.aboutHostname": "Nombre",
  "easyHome.aboutUptime": "Tiempo activo",
  "easyHome.aboutEnvironment": "Entorno",
  "easyHome.aboutOs": "Sistema operativo",
  "easyHome.aboutKernel": "Núcleo",
  "easyHome.aboutArchitecture": "Arquitectura",
  "easyHome.aboutObserved": "Observado",
  "easyHome.details": "Detalles",
  "easyHome.unknownValue": "—",

  /* Easy Care */
  "easyCare.title": "Cuidado y recuperación",
  "easyCare.subtitle":
    "Lo que ve Doctor y los botones que puede pulsar para recuperarse cuando algo va mal.",
  "easyCare.apiReachable": "API disponible",
  "easyCare.apiUnreachable": "API no disponible",
  "easyCare.findingsCount": "hallazgos",
  "easyCare.doctorEmptyTitle": "Sin hallazgos actuales de Doctor",
  "easyCare.doctorEmptyBody":
    "Doctor devolvió un informe vacío. El estado verificado del sistema requiere evidencia adicional que aún no tenemos.",
  "easyCare.doctorEmptyAction": "Abrir Doctor en modo completo",
  "easyCare.doctorUnavailableTitle": "Estado de Doctor no disponible",
  "easyCare.doctorUnavailableBody":
    "No pudimos contactar con Doctor. Esto no es lo mismo que «sin hallazgos»: no podemos confirmar nada hasta que Doctor responda.",
  "easyCare.doctorUnavailableAction": "Reintentar",
  "easyCare.findingOpenAction": "Abrir Doctor",
  "easyCare.doctorLoadingTitle": "Comprobando Doctor…",
  "easyCare.doctorLoadingBody":
    "Doctor aún no ha respondido. Esperamos su primer informe: esto no es lo mismo que «sin hallazgos».",

  "sys.title": "Resumen del sistema",
  "sys.subtitle": "Qué funciona, qué falla y qué está por aplicar.",
  "sys.headline": "Estado general",
  "sys.headlineDescription":
    "Una respuesta clara sobre el dispositivo, basada en observación y Doctor.",
  "sys.sectionHeadline": "Recursos de un vistazo",
  "sys.sectionHeadlineSub":
    "Señales en vivo del sistema, actualizadas a demanda.",
  "sys.cards": "Tarjetas de recursos",
  "sys.cardCpu": "CPU",
  "sys.cardMemory": "Memoria",
  "sys.cardStorage": "Almacenamiento",
  "sys.cardInterfaces": "Interfaces",
  "sys.cardRoutes": "Rutas",
  "sys.cardUptime": "Tiempo activo",
  "sys.cardDns": "DNS",
  "sys.cardClock": "Reloj",
  "sys.identity": "Identidad",
  "sys.identitySub": "Cómo se presenta este dispositivo.",
  "sys.storage": "Almacenamiento",
  "sys.storageSub": "Sistemas de archivos montados.",
  "sys.cores": "núcleos lógicos",
  "sys.percentUsed": "en uso",
  "sys.coresFormat": (n: number) => `${n} núcleos`,
  "sys.observationUnknown": "Desconocido — sin observación actual",
  "sys.percentFormat": (pct: number) => `${pct}% en uso`,
  "sys.uptimeDaysHours": (d: number, h: number) =>
    `${d}d ${h}h desde el último arranque`,
  "sys.uptimeHours": (h: number) => `${h}h desde el último arranque`,
  "sys.uptimeMinutes": (m: number) => `${m}min desde el último arranque`,
  "sys.recentFindings": "Hallazgos recientes",
  "sys.noCurrentFindings": "No hay detalles de hallazgos disponibles.",
  "sys.dataStale":
    "Comprobación incompleta: la observación puede estar anticuada.",
  "sys.recentIncidents": "Incidentes recientes",
  "sys.noIncidents": "Sin incidentes recientes.",
  "sys.loading": "Cargando…",
  "sys.error": "Algo salió mal.",
  "sys.contractMissing": "Contrato de API no implementado.",

  "pageWan.findUplink": "Buscar un uplink",
  "pageWan.defaultGateway": "Puerta de enlace predeterminada:",
  "pageWan.via": "vía",
  "pageWan.noMatch": "Ningún uplink coincide con esta vista.",
  "pageWan.noUplinks": "No hay uplinks configurados.",
  "pageWan.failoverOrder": "Orden de conmutación",
  "pageWan.colInterface": "Interfaz",
  "pageWan.colUplink": "Uplink",
  "pageWan.colState": "Estado",
  "pageWan.colRole": "Rol",
  "pageWan.colHealth": "Salud",
  "pageWan.colIPv4": "IPv4",
  "pageWan.colIPv6": "IPv6",
  "pageWan.colMTU": "MTU",
  "pageMultiwan.topology": "Topología de conmutación",
  "pageMultiwan.edit": "Editar topología",
  "pageMultiwan.save": "Guardar topología",
  "pageMultiwan.cancel": "Cancelar",
  "pageMultiwan.strategy": "Estrategia",
  "pageMultiwan.primary": "Miembro principal",
  "pageMultiwan.intervalSeconds": "Intervalo de sondeo (s)",
  "pageMultiwan.table": "Tabla de políticas",
  "pageMultiwan.selector": "Selector de tráfico (CIDR de origen)",
  "pageMultiwan.members": "Miembros",
  "pageMultiwan.probes": "Sondas de salud",
  "pageMultiwan.addMember": "Añadir miembro",
  "pageMultiwan.addProbe": "Añadir sonda",
  "pageMultiwan.remove": "Quitar",
  "pageMultiwan.selections": "Selección actual",
  "pageMultiwan.health": "Salud de los miembros",
  "pageMultiwan.savedOk": "Topología guardada y persistida.",
  "pageMultiwan.runtimeUnavailable":
    "La monitorización está disponible. Los cambios de rutas requieren un lanzador privilegiado validado y Safe Apply; la edición no está disponible en esta vista previa.",
  "pageMultiwan.saveFailed": "No se pudo guardar. No se cambió nada.",
  "pageMultiwan.confirmReplace":
    "¿Reemplazar toda la topología multi-WAN? La topología anterior se sobrescribe solo tras la confirmación del backend.",
  "pageMultiwan.noGroups": "No hay grupos de conmutación configurados.",
  "pageMultiwan.colMember": "Miembro",
  "pageMultiwan.colInterface": "Interfaz",
  "pageMultiwan.colGateway": "Pasarela",
  "pageMultiwan.colWeight": "Peso",
  "pageMultiwan.colTarget": "Destino de la sonda",
  "pageMultiwan.colMethod": "Método",
  "pageMultiwan.colBoundTo": "Vinculada a",
  "pageMultiwan.colReason": "Motivo",
  "pageMultiwan.colSelected": "Seleccionado",
  "pageMultiwan.colLoss": "Pérdida",
  "pageMultiwan.colRtt": "RTT",
  "pageCapabilities.title": "Hardware y capacidades",
  "pageCapabilities.subtitle":
    "Lo que esta máquina realmente puede hacer, observado.",
  "pageCapabilities.colFeature": "Capacidad",
  "pageCapabilities.colState": "Estado",
  "pageCapabilities.colDetail": "Detalles",
  "pageCapabilities.available": "Disponible",
  "pageCapabilities.unavailable": "No disponible",
  "pageCapabilities.architecture": "Arquitectura",
  "pageCapabilities.kernel": "Núcleo",
  "pageCapabilities.ipv6": "IPv6",
  "pageCapabilities.firewallEngine": "Motor de firewall (nftables)",
  "pageCapabilities.wireless": "Red inalámbrica",
  "pageCapabilities.cellular": "Red móvil (ModemManager)",
  "pageCapabilities.storage": "Almacenamiento de estado del agente",
  "pageCapabilities.binaries": "Binarios requeridos",
  "pageCapabilities.storageFree": "libre",
  "pageCapabilities.readonlyFs": "sistema de archivos de solo lectura",
  "pageCapabilities.loadFailed":
    "Las capacidades no están disponibles en este host.",

  "actionbar.idleAllGood": "Sin cambios pendientes",
  "actionbar.idleQuiet": "En silencio · nada que aplicar",
  "actionbar.idleStale":
    "Comprobación incompleta · la observación puede estar anticuada",
  "actionbar.pending": (n: number) =>
    `${n} cambio${n === 1 ? "" : "s"} esperando aplicarse`,
  "actionbar.apply": "Validar y aplicar",
  "actionbar.discard": "Descartar todo",
  "actionbar.applying": "Aplicando…",
  "actionbar.confirmRequired": (s: number) =>
    `Se requiere confirmación · reversión automática en ${s}s`,
  "actionbar.confirm": "Confirmar",
  "actionbar.rollback": "Revertir",
  "actionbar.failed": "Aplicación falló",
  "actionbar.failedRecovery": "Abrir recuperación",

  "health.healthy": "Saludable",
  "health.needsAttention": "Necesita atención",
  "health.statusIncomplete": "Estado incompleto",
  "health.observationUntrusted": "Datos posiblemente desactualizados",
  "health.unavailable": "No disponible",
  "health.observationFresh": "Observación reciente",
  "health.observationStale": "Observación anticuada",
  "health.observationNone": "Sin observación",

  "search.headingPages": "Páginas",
  "search.headingObjects": "Dispositivos y direcciones",
  "search.headingSections": "Secciones",
  "search.headingActions": "Acciones",
  "search.placeholder": "Buscar páginas y ayuda",
  "search.openHint": "Cerrar · Esc",
  "search.empty": "Sin coincidencias",
  "search.emptyHint": "Pruebe con otro nombre, rol o sección.",
  "search.tooShort": "Sigue escribiendo",
  "search.tooShortHint": "Escribe al menos dos caracteres.",
  "search.resultsHint": (n: number) =>
    `${n} resultado${n === 1 ? "" : "s"} · ↵ para abrir · ↑↓ para mover`,

  "empty.wireguardPeers.title": "Aún no hay pares",
  "empty.wireguardPeers.body":
    "Los pares de WireGuard permiten que otros dispositivos se unan a esta red de forma segura. Cree un par para emitir una clave y configuración.",
  "empty.wireguardPeers.action": "Añadir par de WireGuard",
  "empty.firewallRules.title": "Sin reglas personalizadas",
  "empty.firewallRules.body":
    "El tráfico sigue la política por defecto. Añada una regla para permitir, rechazar o bloquear flujos específicos.",
  "empty.firewallRules.action": "Crear regla de cortafuegos",
  "empty.dhcpLeases.title":
    "Ningún dispositivo ha pedido una dirección todavía",
  "empty.dhcpLeases.body":
    "Ningún cliente ha obtenido dirección en la ventana de observación actual.",
  "empty.dhcpLeases.action": "Ver ámbitos DHCP",
  "empty.xray.title": "Sin perfiles Xray",
  "empty.xray.body": "Cree un perfil para emitir acceso de cliente.",
  "empty.xray.action": "Crear perfil Xray",
  "empty.sites.title": "Sin sitios de replicación",
  "empty.sites.body":
    "Los sitios conectan este dispositivo con otras instalaciones de DuckOS para que la configuración y el estado viajen juntos.",
  "empty.sites.action": "Añadir sitio",
  "empty.vpn.title": "No hay VPN configurada",
  "empty.vpn.body":
    "Configure WireGuard o Xray para exponer este dispositivo a una red remota o a clientes remotos.",
  "empty.interfaces.title": "Sin interfaces",
  "empty.interfaces.body":
    "No hay interfaces visibles. Verifique que el kernel reporta al menos un dispositivo.",
  "empty.routes.title": "Sin rutas",
  "empty.routes.body":
    "Las rutas aparecerán aquí en cuanto el kernel las aprenda.",
  "empty.routes.action": "Crear el primer objeto",
  "empty.dns.title": "Sin configuración DNS",
  "empty.dns.body":
    "Añada un resolver para que este dispositivo sepa adónde enviar las consultas DNS.",
  "empty.dns.action": "Añadir una zona DNS",
  "empty.interfaces.action": "Añadir una interfaz",
  "empty.services.title": "Sin servicios",
  "empty.services.body":
    "Sin servicios listados. Aparecerán nuevos servicios tras el primer ciclo de observación.",
  "empty.generic.title": "Aún no hay nada",
  "empty.generic.body":
    "Esta vista está vacía por ahora. Cuando la función relacionada se configure, aparecerán elementos aquí.",
  "empty.generic.action": "Crear el primer objeto",

  "inspector.tabs.what": "¿Qué es esto?",
  "inspector.tabs.why": "¿Para qué sirve?",
  "inspector.tabs.risk": "¿Qué cambia si lo edito?",
  "inspector.tabs.example": "Ejemplo",
  "inspector.openCTA": "Abrir ayuda de la página",
  "inspector.technicalDetails": "Detalles técnicos",
  "inspector.noObjectSelected": "Seleccione una fila para ver sus detalles.",
  "inspector.kind": "Tipo",
  "inspector.snapshot": "Instantánea",
  "inspector.objectId": "ID del objeto",

  /* Per-domain Inspector copy */
  "inspector.domain.network.interface.what":
    "Las interfaces son las conexiones de red físicas y virtuales de este router: LAN, WAN, puentes, VLAN, túneles.",
  "inspector.domain.network.interface.why":
    "Revise las conexiones activas. Aquí confirma si un puerto está arriba y qué direcciones IPv4/IPv6 tiene asignadas.",
  "inspector.domain.network.interface.risk":
    "Leer siempre es seguro. Editar puede cambiar las interfaces existentes y cortar sesiones activas.",
  "inspector.domain.network.interface.example":
    "eth0 — el puerto WAN — aparece arriba con una dirección IPv4 y una IPv6 asignadas por el proveedor.",

  "inspector.domain.network.address.what":
    "Una dirección IP está ligada a una interfaz concreta. Junto con la longitud de prefijo define la subred en la que participa.",
  "inspector.domain.network.address.why":
    "Compruebe qué interfaz posee una IP, la longitud del prefijo y si la dirección es accesible.",
  "inspector.domain.network.address.risk":
    "Leer es seguro. Editar puede mover direcciones entre interfaces y afectar sesiones activas.",
  "inspector.domain.network.address.example":
    "192.0.2.1/24 en eth0 pertenece al puente LAN; 203.0.113.4/32 en eth1 es la dirección WAN del proveedor.",

  "inspector.domain.network.firewall.rule.what":
    "Las reglas del firewall deciden qué tráfico se permite, rechaza o descarta entre redes. Se evalúan en orden hasta que una coincida.",
  "inspector.domain.network.firewall.rule.why":
    "Añada excepciones a la política por defecto, por ejemplo para exponer un servicio en la LAN o bloquear un destino.",
  "inspector.domain.network.firewall.rule.risk":
    "Reglas mal escritas pueden dejarle fuera del router o exponer servicios. Los cambios pasan por Safe Apply.",
  "inspector.domain.network.firewall.rule.example":
    "Permitir TCP 443 desde la LAN a un host interno para que el panel del hogar sea accesible desde el teléfono por Wi-Fi.",

  "inspector.domain.network.firewall.set.what":
    "Los sets de firewall son grupos reutilizables de direcciones, puertos o interfaces a los que las reglas pueden referirse por nombre.",
  "inspector.domain.network.firewall.set.why":
    "Defina el set una vez y úselo en muchas reglas: la política se mantiene legible y un cambio se aplica en todos lados.",
  "inspector.domain.network.firewall.set.risk":
    "Renombrar o eliminar un set puede romper cualquier regla que lo use.",
  "inspector.domain.network.firewall.set.example":
    "Un set llamado «guest-clients» contiene todas las direcciones del puente de invitados y una sola regla les da solo internet.",

  "inspector.domain.network.lease.what":
    "Una concesión DHCP es la asignación temporal entre una dirección MAC y una IP que el servidor DHCP ha entregado.",
  "inspector.domain.network.lease.why":
    "Vea qué dispositivos obtuvieron dirección, cuándo expira y de qué rango procede.",
  "inspector.domain.network.lease.risk":
    "Leer es seguro. Quitar una concesión obliga al cliente a renovarla en el siguiente contacto.",
  "inspector.domain.network.lease.example":
    "Phone-on-wifi — 192.168.1.42 — concesión válida 12 horas desde el rango del hogar.",

  "inspector.domain.wireguard.server.what":
    "Un servidor WireGuard es la cara pública de la VPN: escucha en un puerto UDP y acepta conexiones de los peers configurados.",
  "inspector.domain.wireguard.server.why":
    "Configure un servidor cuando quiera exponer la LAN, enrutar todo el tráfico de los clientes por este router o enlazar dos sedes.",
  "inspector.domain.wireguard.server.risk":
    "Un puerto o clave incorrectos impedirán que los peers se conecten. Cambiar la clave invalida la configuración de todos los peers.",
  "inspector.domain.wireguard.server.example":
    "Servidor «home-vpn» escucha en UDP 51820 en el túnel 10.66.0.0/24 y envía el tráfico de los peers por la WAN.",

  "inspector.domain.wireguard.peer.what":
    "Un peer WireGuard es un cliente o sede remota que se conecta a un servidor WireGuard de este router.",
  "inspector.domain.wireguard.peer.why":
    "Añada un peer por cada dispositivo o sede en la VPN. Cada peer obtiene su propio par de claves y dirección de túnel.",
  "inspector.domain.wireguard.peer.risk":
    "Eliminar un peer desconecta de inmediato a ese dispositivo de la VPN. La clave pública no se recupera tras el borrado.",
  "inspector.domain.wireguard.peer.example":
    "Peer «alice-laptop» se conecta desde el teléfono en itinerancia y obtiene la dirección de túnel fija 10.66.0.2.",

  "inspector.domain.xray.server.what":
    "Un servidor Xray es un punto de proxy en este router que reenvía el tráfico de los usuarios configurados.",
  "inspector.domain.xray.server.why":
    "Configure un servidor Xray cuando quiera que los usuarios salgan a internet por este router con un protocolo y puerto concretos.",
  "inspector.domain.xray.server.risk":
    "Un transporte o credenciales mal configurados impedirán la conexión de todos los usuarios. La elección del protocolo afecta a la compatibilidad.",
  "inspector.domain.xray.server.example":
    "Servidor «edge-1» acepta VLESS+Reality en TCP 443 y envía el tráfico de los usuarios a la WAN.",

  "inspector.domain.xray.user.what":
    "Un usuario Xray es un cliente con credenciales de un servidor Xray. Cada usuario tiene identidad (UUID), cifrado y límites de tráfico.",
  "inspector.domain.xray.user.why":
    "Cree un usuario por persona o dispositivo. Reciben una cadena de conexión o enlace para su cliente.",
  "inspector.domain.xray.user.risk":
    "Eliminar un usuario revoca su acceso al instante. No se recupera a menos que se hayan exportado sus credenciales.",
  "inspector.domain.xray.user.example":
    "Usuario «family-phone» usa autenticación por UUID, flujo «xtls-rprx-vision» y 100 GiB al mes.",

  "inspector.domain.dns.zone.what":
    "Una zona DNS es un trozo del espacio de nombres sobre el que este router es autoritativo, por ejemplo la zona local del hogar.",
  "inspector.domain.dns.zone.why":
    "Inspeccione qué zonas existen, qué registros contienen y qué servidores las sirven.",
  "inspector.domain.dns.zone.risk":
    "Leer es seguro. Editar zonas puede cambiar cómo se resuelven los nombres en la LAN.",
  "inspector.domain.dns.zone.example":
    "La zona «home.lan» sirve registros para cada dispositivo de la LAN y reenvía los nombres desconocidos a los resolvers externos.",

  "inspector.domain.dhcp.subnet.what":
    "Una subred DHCP define el pool de direcciones y los parámetros (puerta de enlace, DNS, tiempo de concesión) que reciben los clientes de un segmento.",
  "inspector.domain.dhcp.subnet.why":
    "Configure una subred DHCP por cada segmento de LAN. Define el rango desde el que el servidor reparte direcciones.",
  "inspector.domain.dhcp.subnet.risk":
    "Valores de gateway o DNS incorrectos pueden aislar a los clientes de internet o de la resolución de nombres local.",
  "inspector.domain.dhcp.subnet.example":
    "Subred «lan-home» reparte 192.168.1.100–192.168.1.250 con 24 horas de concesión; gateway y DNS son el propio router.",

  "inspector.domain.route.map.what":
    "Un route map compara y reescribe atributos de enrutamiento, por ejemplo la preferencia local de un prefijo anunciado a un peer BGP.",
  "inspector.domain.route.map.why":
    "Se usa en BGP y policy routing. Cree uno cuando necesite controlar qué rutas se aceptan, anuncian o modifican.",
  "inspector.domain.route.map.risk":
    "Un route map con «permit» vacío puede dejar pasar todos los prefijos sin querer. Añada siempre un deny o match explícito.",
  "inspector.domain.route.map.example":
    "Map «set-localpref-200» coincide con la prefix-list «customer-routes» y sube la preferencia local a 200 en las rutas aceptadas.",

  "inspector.domain.bgp.peer.what":
    "Un peer BGP es un router vecino con el que este router intercambia información de enrutamiento.",
  "inspector.domain.bgp.peer.why":
    "Configure un peer para aprender rutas de un proveedor o para anunciar sus propios prefijos.",
  "inspector.domain.bgp.peer.risk":
    "Un peer mal configurado puede flappear o anunciar prefijos no deseados. Las sesiones deben acordar ASN, hold time y autenticación.",
  "inspector.domain.bgp.peer.example":
    "Peer «upstream-A» conecta con ASN 64500 sobre TCP 179 con autenticación BGP MD5 y anuncia 203.0.113.0/24.",

  "inspector.domain.ospf.area.what":
    "Un área OSPF es una agrupación lógica de routers y enlaces dentro de un sistema autónomo OSPF.",
  "inspector.domain.ospf.area.why":
    "Vea la topología de áreas y los routers que participan en cada una.",
  "inspector.domain.ospf.area.risk":
    "Una mala configuración de área puede romper el enrutamiento intra-área. Solo lectura por defecto.",
  "inspector.domain.ospf.area.example":
    "Área 0.0.0.0 (backbone) conecta este router con el resto de la red de la sede.",

  "inspector.domain.qos.class.what":
    "Una clase QoS agrupa el tráfico que debe recibir el mismo tratamiento, por ejemplo el tráfico de voz con baja latencia.",
  "inspector.domain.qos.class.why":
    "Defina una clase por tipo de tráfico y luego asigne colas, shaping o policing.",
  "inspector.domain.qos.class.risk":
    "Editar una clase afecta a todos los flujos que coincidan. Una clase mal configurada puede dejar sin ancho de banda a otros tráficos.",
  "inspector.domain.qos.class.example":
    "La clase «voice» coincide con UDP 5060 y 10000–20000 y va a una cola prioritaria.",

  "inspector.domain.page.network":
    "Vea todas las interfaces activas de este router. Solo lectura; la configuración completa está en las subpáginas.",
  "inspector.domain.page.wan":
    "Gestione las conexiones hacia el proveedor. Edite solo si entiende los nuevos valores: los cambios pasan por Safe Apply.",
  "inspector.domain.page.lan":
    "Configure las redes locales y los clientes conectados. Los cambios pueden desconectar brevemente a los clientes Wi-Fi.",
  "inspector.domain.page.routes":
    "Consulte y edite la tabla de rutas y las sesiones BGP. Solo lectura; las ediciones de route map aplican al instante.",
  "inspector.domain.page.firewall":
    "Aquí viven las reglas personalizadas del firewall. La política por defecto sigue aplicando mientras no haya coincidencia explícita.",
  "inspector.domain.page.dns":
    "Vea las zonas que sirve este router y los resolvers externos a los que reenvía.",
  "inspector.domain.page.dhcp":
    "Vea las concesiones activas y las subredes configuradas. Quitar una concesión obliga al cliente a renovarla en el siguiente contacto.",
  "inspector.domain.page.services":
    "Consulte el estado de cada subsistema: sockets a la escucha, salud del proceso, último error. Los cambios pasan por Safe Apply.",

  /* Legacy chrome strings */
  "chrome.filter": "Filtro",
  "chrome.typeToFilter": "Escriba para filtrar…",
  "chrome.allAvailability": "Todos",
  "chrome.availableOnly": "Disponibles",
  "chrome.nonAvailable": "No disponibles",
  "chrome.availability": "Disponibilidad",
  "chrome.create": "Crear",
  "chrome.edit": "Editar",
  "chrome.delete": "Eliminar",
  "chrome.actions": "Acciones",
  "chrome.ofTotal": (n: number, total: number) => `${n} de ${total}`,
  "chrome.technicalDetails": "Detalles técnicos",
  "chrome.collectionSnapshot": "Instantánea interna",
  "chrome.emptyKind": "Aún no hay nada aquí.",
  "chrome.total": "Total",
  "chrome.active": "Activos",
  "chrome.issues": "Problemas",

  "v4.allTechnicalColumns": "Mostrar columnas técnicas",
  "v4.hideTechnicalColumns": "Ocultar columnas técnicas",
  "v4.emptyFor": "Sin elementos para esta vista.",
  "v4.viewFull": "Ver en modo Completo",
  "v4.refresh": "Actualizar",
  "v4.copyAction": "Copiar",
  "v4.copied": "Copiado",
  "v4.since": "desde",
  "v4.units.bytes": (n: number) => formatBytes(n),
  "v4.units.percent": (n: number) => `${Math.round(n)}%`,

  /* Speed Lab (P090) */
  "speedlab.title": "Duck Speed Lab",
  "speedlab.subtitle":
    "Mediciones acotadas de latencia, HTTP y rendimiento contra una lista de destinos permitidos. Cada sonda se ejecuta aislada en el agente.",
  "speedlab.newProbe": "Nueva sonda",
  "speedlab.kind": "Tipo de sonda",
  "speedlab.kindLatency": "Latencia (RTT de handshake TCP)",
  "speedlab.kindHttp": "HTTP (RTT de HEAD)",
  "speedlab.kindThroughput": "Rendimiento (cuerpo HTTP GET)",
  "speedlab.host": "Host",
  "speedlab.port": "Puerto",
  "speedlab.url": "URL",
  "speedlab.duration": "Duración (segundos, 1–30)",
  "speedlab.samples": "Límite de muestras (1–1024)",
  "speedlab.label": "Etiqueta (opcional)",
  "speedlab.start": "Iniciar",
  "speedlab.cancel": "Cancelar",
  "speedlab.state": "Estado",
  "speedlab.stateIdle": "Inactivo",
  "speedlab.stateRunning": "En curso",
  "speedlab.stateCompleted": "Completado",
  "speedlab.stateFailed": "Fallido",
  "speedlab.stateCancelled": "Cancelado",
  "speedlab.results": "Resultados",
  "speedlab.resultSamples": "Muestras",
  "speedlab.resultMin": "Mín",
  "speedlab.resultAvg": "Media",
  "speedlab.resultMax": "Máx",
  "speedlab.resultP50": "p50",
  "speedlab.resultP95": "p95",
  "speedlab.resultP99": "p99",
  "speedlab.resultBytes": "Bytes transferidos",
  "speedlab.resultSeconds": "Transcurrido (segundos)",
  "speedlab.resultBps": "Rendimiento (bytes/s)",
  "speedlab.resultMbps": "Rendimiento (Mbps)",
  "speedlab.caveat":
    "Esto es el rendimiento hacia el destino configurado, no el ancho de banda de Internet.",
  "speedlab.emptyState": "Configure una sonda y pulse Iniciar.",
  "speedlab.colMetric": "Métrica",
  "speedlab.colValue": "Valor",
  "speedlab.colCaveat": "Nota",
  "speedlab.invalidUrl": "La URL debe comenzar por http:// o https://",
  "speedlab.hostRequired": "Host obligatorio para sondas de latencia",
  "speedlab.portRequired": "Puerto obligatorio para sondas de latencia",
  "speedlab.probeId": "Sonda",
  "speedlab.startedAt": "iniciada",
  "speedlab.finishedAt": "finalizada",
  "speedlab.notPing": "El RTT de handshake TCP no es un ping ICMP.",

  /* UPnP / NAT-PMP / PCP / Wake (P065) */
  "upnp.title": "Descubrimiento de servicios",
  "upnp.subtitle":
    "Mapeos dinámicos de puertos y Wake-on-LAN. Desactivado por defecto. Actívelo solo en LAN/VLAN de confianza.",
  "upnp.serviceStatus": "Estado del servicio",
  "upnp.protocolUpnp": "UPnP IGD",
  "upnp.protocolNatpmp": "NAT-PMP",
  "upnp.protocolPcp": "PCP",
  "upnp.protocolWake": "Wake-on-LAN",
  "upnp.serviceOff": "Desactivado",
  "upnp.serviceOn": "Activado",
  "upnp.trustedNetworks": "Redes de confianza",
  "upnp.activeMappings": "Mapeos dinámicos activos",
  "upnp.wakeAction": "Activar dispositivo",
  "upnp.enable": "Activar",
  "upnp.disable": "Desactivar",
  "upnp.revoke": "Revocar",
  "upnp.wake": "Activar",
  "upnp.wakeMac": "MAC destino",
  "upnp.wakeNetwork": "Interfaz de red",
  "upnp.wakeSent": "Paquete enviado",
  "upnp.warning":
    "Los mapeos dinámicos están desactivados por defecto y solo deben activarse en LAN de confianza.",
  "upnp.mappingProtocol": "Protocolo",
  "upnp.mappingClient": "Cliente",
  "upnp.mappingExternalPort": "Puerto externo",
  "upnp.mappingInternal": "Destino interno",
  "upnp.mappingAge": "Antigüedad",
  "upnp.mappingExpires": "Caduca",
  "upnp.mappingSource": "Origen",
  "upnp.protocolsLabel": "Protocolos activados",
  "upnp.ttlLabel": "TTL del mapeo (segundos)",
  "upnp.allowListLabel": "Clientes permitidos (CIDR)",
  "upnp.runtimeState": "Estado de ejecución",
  "upnp.disabledByChoice":
    "Desactivado por decisión del operador — no es un fallo.",
  "upnp.noMappings": "No hay mapeos activos en esta red.",
  "upnp.macInvalid":
    "La MAC debe tener seis octetos hexadecimales separados por dos puntos.",
  "upnp.sendWake": "Enviar paquete mágico",
  "upnp.notOnline":
    "Wake solo confirma el envío del paquete, no que el dispositivo esté en línea.",
  "upnp.listenersTitle": "Escuchas de protocolo",
  "upnp.listenersOff": "No hay escuchas de protocolo en ejecución.",
  "upnp.listenersExternal": "Dirección externa observada",
  "upnp.listenersRequests": "Solicitudes atendidas",
  "upnp.listenersDenied": "Solicitudes rechazadas",
  "upnp.listenersCreated": "Mapeos creados",
  "upnp.rejectionsTitle": "Solicitudes rechazadas",
  "upnp.noRejections": "No hay solicitudes rechazadas registradas.",
};

const v4: V4Messages = { en, ru, de, es };

/* Verify at module load: every key in `en` must exist in every locale. */
const REQUIRED = Object.keys(en);
for (const loc of ["ru", "de", "es"] as const) {
  const missing = REQUIRED.filter((k) => !(k in v4[loc]));
  if (missing.length) {
    throw new Error(
      `v4-strings: locale "${loc}" is missing keys: ${missing.join(", ")}`,
    );
  }
  for (const k of REQUIRED) {
    const eVal = (en as Record<string, unknown>)[k];
    const rVal = (v4[loc] as Record<string, unknown>)[k];
    if (typeof eVal === "function" && typeof rVal !== "function") {
      throw new Error(
        `v4-strings: locale "${loc}" key "${k}" must be a function`,
      );
    }
  }
}

export type { V4 };
export const v4Messages = v4;

export function v4t(
  locale: Locale,
  path: keyof V4 | string,
  ...args: unknown[]
): string {
  const bundle = v4[locale];
  const fallback = v4.en;
  const raw =
    (bundle as Record<string, unknown>)[path as string] ??
    (fallback as Record<string, unknown>)[path as string];
  if (typeof raw === "function") {
    return (raw as (...a: unknown[]) => string)(...args);
  }
  if (typeof raw === "string") return raw;
  return String(path);
}

// Legacy components carry English UI labels as metadata. Resolve only
// known labels. Never translate values, object names or identifiers.
export function uiLabel(locale: Locale, label: string) {
  const key = "label." + label;
  if (Object.prototype.hasOwnProperty.call(v4.en, key)) return v4t(locale, key);
  const normalized = "label." + label.charAt(0).toUpperCase() + label.slice(1);
  return locale !== "en" &&
    Object.prototype.hasOwnProperty.call(v4.en, normalized)
    ? v4t(locale, normalized)
    : label;
}

/* — helpers — */
function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n === 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  const fixed = v >= 100 ? 0 : v >= 10 ? 1 : 2;
  return `${v.toFixed(fixed)} ${units[i]}`;
}

function pluralRu(n: number, one: string, few: string, many: string): string {
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) return one;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return few;
  return many;
}
