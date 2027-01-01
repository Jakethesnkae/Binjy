# Goes back to copies with install.sh, in a folder of its own and with a docker that only takes notes.
set -e
D=$(mktemp -d); mkdir -p $D/M/backup $D/bin; printf '#!/bin/bash\necho "$@" >>'$D'/log\n' >$D/bin/docker; printf '#!/bin/sh\necho 0\n' >$D/bin/id; chmod +x $D/bin/*
echo old1 >$D/M/backup/mizly-2026-12-30.db; echo old2 >$D/M/backup/mizly-2026-12-31.db; echo s >$D/M/backup/secret; echo now >$D/M/mizly.db; echo w >$D/M/mizly.db-wal; echo s2 >$D/M/secret
sed "s#FOLDER=/home/Mizly#FOLDER=$D/M#" $(dirname "$0")/../install.sh >$D/i.sh
PATH=$D/bin:$PATH bash $D/i.sh restore; [ "$(cat $D/M/mizly.db)" = old2 ] && [ ! -e $D/M/mizly.db-wal ] && [ "$(cat $D/M/before-restore/mizly.db)" = now ] && [ "$(cat $D/M/secret)" = s ] && echo ok newest
PATH=$D/bin:$PATH bash $D/i.sh restore 2026-12-30; [ "$(cat $D/M/mizly.db)" = old1 ] && echo ok day
PATH=$D/bin:$PATH bash $D/i.sh restore 2020-01-01 && exit 1 || echo ok none
PATH=$D/bin:$PATH bash $D/i.sh restore '../x' && exit 1 || echo ok bad
cat $D/log
