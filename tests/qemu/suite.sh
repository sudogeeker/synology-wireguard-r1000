#!/bin/bash
# Run guests serially. Each reboot uses the same private test volume until a new installation.
set -euo pipefail
cd "$(dirname "$0")/../.."
vm=build/work/vm
test -x "$vm/ramdisk"
if (( $# == 0 ));then
    set -- native installer upgrade install incompatible delay gateway watchdog gui boot1 gui2 disabled guirevoke removed
fi
for phase;do
    [[ $phase =~ ^[a-z0-9]+$ ]] || exit 2
    echo "Booting $phase"
    if ! bash tests/qemu/vm.sh "$phase" > "build/work/phase-$phase.log" 2>&1;then
        tail -30 "build/work/phase-$phase.log"
        if [[ -f $vm/$phase.log ]];then tail -25 "$vm/$phase.log";fi
        exit 1
    fi
    grep -E 'SYNOWG TEST|^Browser ' "build/work/phase-$phase.log"
done
