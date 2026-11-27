#################################
## This script is for install plugin
##
#################################

#!/bin/sh

PLUGIN_DIR="/mnt/plugin"
PLUGIN_NAME="@PLUGIN_NAME@"
PLUGIN_INFO_SCRIPT="make_plugin_info.sh"
PLUGIN_INFO_XMLFILE="${PLUGIN_DIR}/${PLUGIN_NAME}/web/info.dat"
DOWNLOAD_DIR="/firmware/plugin"

#Files & directorys list. If files & directorys is added, should add in this list
FILE_LIST="
  pre_startup.sh
  post_startup.sh
  bin
  lib
  libs
  script
  web
"

plugin_update=""
plugin_status=""
plugin_xml_name=""

if [ -d ${PLUGIN_DIR}/${PLUGIN_NAME} ]; then
  plugin_update="update"
  plugin_status=`xmllint --xpath '/plugin_info/status/text()' ${PLUGIN_INFO_XMLFILE}`
else
  plugin_update="new"
fi

rm -rf ${PLUGIN_DIR}/${PLUGIN_NAME}
#Create directory 
if [ ! -d ${PLUGIN_DIR}/${PLUGIN_NAME} ]; then
  mkdir -p ${PLUGIN_DIR}/${PLUGIN_NAME}
fi

#Copy files (entries the package does not have are skipped)
copy_status="success"
for LIST in ${FILE_LIST}
do
  [ -e ${DOWNLOAD_DIR}/${LIST} ] || continue
  cp -rf ${DOWNLOAD_DIR}/${LIST} ${PLUGIN_DIR}/${PLUGIN_NAME} || copy_status="fail"
done

#A partial copy must not run: remove it and report the failure to ipnc
if [ $copy_status = "fail" ]; then
  rm -rf ${PLUGIN_DIR}/${PLUGIN_NAME}
  ${PLUGIN_DIR}/${PLUGIN_INFO_SCRIPT}
  rm -rf ${DOWNLOAD_DIR}
  echo "Fail to copy plug-in files"
  exit 1
fi

#make plugin environment for system
${PLUGIN_DIR}/${PLUGIN_NAME}/pre_startup.sh
${PLUGIN_DIR}/${PLUGIN_INFO_SCRIPT}

rm -rf ${DOWNLOAD_DIR}
rm -rf /firmware/plug-in*
plugin_xml_name=`xmllint --xpath '/plugin_info/name/text()' ${PLUGIN_INFO_XMLFILE}`
#You can notify install status to web
#if you want to reboot when install finished, should set this variable to "reboot"
status="success"

if [ $status = "success" ]; then
  echo "Success ${plugin_xml_name} ${plugin_update}"
fi
if [ $status = "fail" ]; then
  echo "Fail"
fi
if [ $status = "reboot" ]; then
  echo "Reboot"
  sleep 1
  reboot
fi

#if plugin has web.conf, should be kill webserver. ipnc will recover webserver
killall -9 lighttpd

exit 0

