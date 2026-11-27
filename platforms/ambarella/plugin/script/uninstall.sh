#!/bin/sh

PLUGIN_NAME="@PLUGIN_NAME@"
PLUGIN_DIR="/mnt/plugin"

#stop the plugin
${PLUGIN_DIR}/${PLUGIN_NAME}/script/startapp.sh stop

#remove plugin datas
rm -rf ${PLUGIN_DIR}/${PLUGIN_NAME}

#update xml file
${PLUGIN_DIR}/make_plugin_info.sh
