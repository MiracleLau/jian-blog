#!/bin/sh
set -eu
cd /opt/myblog
export BLOG_DATA_DIR=/var/lib/myblog
umask 077
./blog backup -out "/var/backups/myblog-$(date +%Y%m%d-%H%M).zip"
# 保留最近 14 份
ls -1t /var/backups/myblog-*.zip | tail -n +15 | xargs -r rm -f
