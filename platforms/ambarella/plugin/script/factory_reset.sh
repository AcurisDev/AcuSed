#!/bin/sh
PLUGIN_NAME="@PLUGIN_NAME@"
PLUGIN_DIR="/mnt/plugin"
PLUGIN_CONF_PATH="${PLUGIN_DIR}/.config"

echo "============= @PLUGIN_NAME@ factory reset"
${PLUGIN_DIR}/${PLUGIN_NAME}/script/startapp.sh stop fd_reset
rm -rf ${PLUGIN_CONF_PATH}/${PLUGIN_NAME}
${PLUGIN_DIR}/${PLUGIN_NAME}/pre_startup.sh

echo "${PLUGIN_NAME} factory reset complete"
