#!/bin/sh

PLUGIN_DIR="/mnt/plugin"
PLUGIN_NAME="@PLUGIN_NAME@"

SCRIPT_DIR="${PLUGIN_DIR}/${PLUGIN_NAME}/script"
SCRIPT_NAME="startapp.sh"

#run app start script
CHECK_APP_RUN=`grep -rn status ${PLUGIN_DIR}/${PLUGIN_NAME}/web/info.dat | grep running`

if [ ! -z "$CHECK_APP_RUN" ]; then
	${SCRIPT_DIR}/${SCRIPT_NAME} $1 $2 &
fi
