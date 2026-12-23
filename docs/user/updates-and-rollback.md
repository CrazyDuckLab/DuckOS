# Update DuckOS and roll back

[По-русски](updates-and-rollback-ru.md)

Use this guide on a Debian 13 router installed from an official v1.0.2, v1.0.3 or v1.0.4 archive. Check `cat /opt/duckos/current/VERSION` and `dpkg --print-architecture` on the router. For earlier, custom or modified builds, stop here and check compatibility first. Keep your configuration and identity data in place.

| Running now | Next step |
|---|---|
| v1.0.2 | Install [v1.0.3](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.3), verify it, then continue to v1.0.4. |
| v1.0.3 | Install [v1.0.4](https://github.com/CrazyDuckLab/DuckOS/releases/tag/v1.0.4). |
| v1.0.4 | You’re current. On a fresh install you can prepare for the next update now. |

Take a backup, keep console access and finish any pending network changes. Check free space on `/opt` and `/var/lib`. Allow for another full release and a copy of the signed package. API and Agent restart during the switch. Expect a brief interruption and a new sign-in.

## Enable updates once

If you already see a healthy current release in Updates, skip to the next section. If you have your own update keys or an existing journal, preserve them and consult the [supervisor guide](../updater-supervisor.md).

Run the following on the router. The script downloads from GitHub over HTTPS. First verify the script hash against a copy of these instructions you trust. It pins the [public Ed25519 key](../../packaging/duckos-updates-v1.pub). The SHA-256 of the **32 raw key bytes** is `851d0389110e8f02656c1a27c3c060320afae33c6238fe20d055d81c051f91ac`.

```bash
(
  set -eu
  umask 077
  cd "$(mktemp -d)"
  current=$(cat /opt/duckos/current/VERSION)
  case "$current" in v1.0.2|v1.0.3|v1.0.4) ;; *) exit 1 ;; esac
  case "$(dpkg --print-architecture)" in
    amd64) arch=amd64 ;;
    arm64) arch=arm64 ;;
    armhf) arch=armv7 ;;
    *) exit 1 ;;
  esac
  base=https://github.com/CrazyDuckLab/DuckOS/releases/download
  file="duckos-$current-linux-$arch.duck"
  curl --proto '=https' --proto-redir '=https' -fLsS "$base/v1.0.4/enable-updates.sh" -o enable-updates.sh
  echo '2cfcceeba0a24db266ad52a826b3badb03bcf2999bc7c4352e95f095e6cf9c3b  enable-updates.sh' | sha256sum -c -
  curl --proto '=https' --proto-redir '=https' -fLsS "$base/$current/$file" -o "$file"
  sudo bash enable-updates.sh "$file"
)
```

The first `.duck` matches the **installed version**. The script checks its signature, file contents and permissions, the service files and the live build. It registers that version for rollback and starts `duck-updater`. It leaves network settings, user accounts and the installed release intact. A fresh install has no previous version until the first successful switch.

For an offline router, download the script and the matching signed package elsewhere. Transfer both to a private directory on the router, check the script hash as above and run the last command with the actual filename.

## Install the next version

Download the **next** `.duck` from GitHub Releases to the computer you use to open the dashboard. For v1.0.4 use the values below. For v1.0.3 replace `v1.0.4` with `v1.0.3` throughout.

| Debian | Signed download | Release ID and version | Architecture in the dashboard |
|---|---|---|---|
| amd64 | [duckos-v1.0.4-linux-amd64.duck](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-amd64.duck) | `v1.0.4` | `amd64` |
| arm64 | [duckos-v1.0.4-linux-arm64.duck](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-arm64.duck) | `v1.0.4` | `arm64` |
| armhf | [duckos-v1.0.4-linux-armv7.duck](https://github.com/CrazyDuckLab/DuckOS/releases/download/v1.0.4/duckos-v1.0.4-linux-armv7.duck) | `v1.0.4` | `arm` |

**Leave a minute between switches**, including after initial installation. The API and Agent each allow five starts in 60 seconds. Leave room for automatic recovery. If an upload drops, check the candidate and the running version. Repeat the upload only if the previous release is healthy and the candidate is absent.

1. Sign in as Owner through your [SSH tunnel](getting-started.md). Open [Updates](http://127.0.0.1:8080/#/system/updates). Enter both fields including the `v`, then the architecture. Choose the file. This uploads it for verification.
2. Check the candidate and the current release. If the correct candidate is already present, skip uploading it again. Activate it and confirm.
3. Wait for services to restart. In v1.0.2 and v1.0.3 an early success message can appear while the check is still running. Reload, sign in again and check that the current release and the running build match the target, the previous release matches the old version and health has passed. You can also run `/opt/duckos/current/bin/duck --version` on the router and compare the commit with the release tag. Check your network and a client device.

## Roll back

Check **Previous release** first. Select **Roll back** and confirm. Sign in again and repeat step 3 with the versions reversed. This switches the software. Accounts and network settings are shared, so changes made after the update stay in effect. To return to the newer version, confirm it is now listed as Previous and roll back again.

If the service cannot verify a new build, it tries to restore the prior one. If the status is unclear, stop and check `sudo journalctl -u duck-updater -u duck-agent -u duck-api -n 80 --no-pager` locally. Keep the journal and release files intact. See [recovery](recovery.md).

### If systemd throttled a rapid series of switches

Inspect `systemctl show duck-agent duck-api -p Id -p Result`. Only for `start-limit-hit` with no other underlying failure, wait for the operation to finish and at least a minute after the last start attempt. At the console, check that `readlink /opt/duckos/current` and `sudo readlink /var/lib/duckos-updater/active` name the same release. The former includes a `releases/` prefix. If they differ, stop and preserve the journal.

```sh
sudo systemctl start duck-agent.service duck-api.service
sudo systemctl restart duck-updater.service
sudo systemctl is-active duck-agent duck-api duck-updater
```

Sign in again and check the build and connectivity. A prior failed transition can leave health unconfirmed until a successful switch. If `recovery_required` persists, stop and inspect the journal. Keep the restart limit and both releases intact.
