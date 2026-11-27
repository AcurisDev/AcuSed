#!/bin/sh

PLUGIN_NAME="@PLUGIN_NAME@"
PLUGIN_DIR="/mnt/plugin"
PLUGIN_TMPDIR="/tmp/plugin"

tar czvf ${PLUGIN_TMPDIR}/${PLUGIN_NAME}/${PLUGIN_NAME}.logfile.tar.gz  ${PLUGIN_DIR}/${PLUGIN_NAME}/logs/*