#!/bin/sh

PLUGIN_NAME="@PLUGIN_NAME@"
PLUGIN_DIR="/mnt/plugin"
PLUGIN_TMPDIR="/tmp/plugin"

IPNC_WEPDIR="/root/web"

#make plugin log folder
if [ ! -d ${PLUGIN_DIR}/${PLUGIN_NAME}/logs ]; then
  mkdir -p ${PLUGIN_DIR}/${PLUGIN_NAME}/logs
fi

#copy uninstall script
if [ ! -d ${PLUGIN_TMPDIR}/${PLUGIN_NAME} ]; then
  mkdir -p ${PLUGIN_TMPDIR}/${PLUGIN_NAME}
fi
cp ${PLUGIN_DIR}/${PLUGIN_NAME}/script/uninstall.sh ${PLUGIN_TMPDIR}/${PLUGIN_NAME}

#link /root/web/plugin
if [ ! -L /root/web/plugin ]; then
  ln -s ${PLUGIN_TMPDIR} /root/web/plugin
fi

#create linked files for web (only if this plug-in ships web pages)
rm -rf ${IPNC_WEPDIR}/cgi-bin/admin/${PLUGIN_NAME}
if [ -d ${PLUGIN_DIR}/${PLUGIN_NAME}/web/www ]; then
  ln -s ${PLUGIN_DIR}/${PLUGIN_NAME}/web/www ${IPNC_WEPDIR}/cgi-bin/admin/${PLUGIN_NAME}
fi

#You can copy or link another files for plugin
