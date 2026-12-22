#!/usr/bin/env bash
# go test -exec runs in the package directory. The same selector splits
# mixed packages into two complementary runs of the same race binary.
set -euo pipefail
root=$(cd -- "$(dirname -- "$0")/.." && pwd)
case "$PWD" in
  "$root/internal/network")
    # The real refresh gate requires networkd 257. Give the container
    # only the test binary, without network access or the checkout.
    qualified='^TestQualifiedRefreshAcceptsUnownedLinkWithStaleNetworkFile$'
    "$@" -test.skip="$qualified"
    exec docker run --rm --network none --cap-drop ALL --security-opt=no-new-privileges \
      --user "$(id -u):$(id -g)" --mount "type=bind,src=$1,dst=/network.test,readonly" \
      duckos-networkd:ci /network.test "${@:2}" -test.run="$qualified"
    ;;
  "$root/internal/restore") ;;
  "$root/cmd/duck-agent"|"$root/internal/engine"|"$root/tests/layer_l")
    restore='^Test(H09PublicEngineAgentRestoreService|H09EngineStartupResolvesDurableAdmissionWithoutNewApply|DV08_PublicEngineAgentChain)$'
    "$@" -test.skip="$restore"
    set -- "$@" -test.run="$restore"
    ;;
  *) exec "$@" ;;
esac

# Only the restore service fixtures need chown(0, 0) and private mounts.
exec sudo -n unshare --mount --net --propagation private -- bash -ec '
  mount -t tmpfs tmpfs /run
  ip link set lo up
  exec "$@"
' bash "$@"
