#!/usr/bin/env bash
# Run by hand (ticket #428): chip-tool commissions a running vclu's Matter bridge by its manual
# code, reads the bridge's parts and switches a bridged light on and off.
#   dev/matter/chip-tool.sh <manual-code> <endpoint> [node-id]
# The code and the endpoint are on the panel's Matter page (open the pairing window first when
# the bridge is already paired). Needs chip-tool (connectedhomeip) on the same network.
set -euo pipefail
code=${1:?manual code from the Matter page}
ep=${2:?endpoint of a light from the Matter page}
node=${3:-4242}

chip-tool pairing code "$node" "$code"
chip-tool descriptor read parts-list "$node" 1          # the Aggregator lists the bridged devices
chip-tool bridgeddevicebasicinformation read node-label "$node" "$ep"
chip-tool onoff on "$node" "$ep"
chip-tool onoff read on-off "$node" "$ep"
sleep 2
chip-tool onoff off "$node" "$ep"
chip-tool onoff read on-off "$node" "$ep"
echo "Now switch the light in vclu (panel or wall): the next read follows it."
read -r -p "Enter to read again "
chip-tool onoff read on-off "$node" "$ep"
