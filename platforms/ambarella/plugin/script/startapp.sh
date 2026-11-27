#!/bin/sh

APPNAME=@APPNAME@
export PLUGIN_NAME=@PLUGIN_NAME@   # read by the app (compass_audio handle name, platforms/ambarella/main.go)
RUNDIR="/var/run"
APP_DIR="/mnt/plugin/@PLUGIN_NAME@/bin"
APP_INFO_FILE="/mnt/plugin/@PLUGIN_NAME@/web/info.dat"
# AcuSed: settings file (all engine settings, log file ../logs/acused.log) and the web monitor port.
# WEB_PORT must match output.web.addr in bin/config.yaml (empty = do not open the firewall).
APP_CONFIG="${APP_DIR}/config.yaml"
WEB_PORT=8090

SECOND_ARG="$2"

check_process() {
  if [ $1 = "stop" ]; then
    cnt=1
    while [ "$cnt" -le "30" ]; do
      sleep 1
      check_pid=`pidof $APPNAME`
      echo "$APPNAME stopping $cnt"
      if [  -z "${check_pid}" ]; then
        echo "$APPNAME stoped"
        return 0
      fi
      cnt=$(($cnt+1))
    done
  fi

  if [ $1 = "running" ]; then
    cnt=1
    while [ "$cnt" -le "30" ]; do
      sleep 1
      check_pid=`pidof $APPNAME`
      echo "$APPNAME starting $cnt"
      if [ ! -z "${check_pid}" ]; then
        echo "$APPNAME running"
        return 0
      fi
      cnt=$(($cnt+1))
    done
  fi
  echo "check process error!!!"
  return 1
}

# AcuSed: the camera's iptables rules live in memory only (lost on reboot) -> allow WEB_PORT on every start.
open_web_port() {
  [ -n "$WEB_PORT" ] || return 0
  for IPT in /usr/sbin/iptables /sbin/iptables; do
    [ -x "$IPT" ] || continue
    $IPT -C INPUT -p tcp --dport "$WEB_PORT" -j ACCEPT 2>/dev/null || \
      $IPT -I INPUT -p tcp --dport "$WEB_PORT" -j ACCEPT 2>/dev/null
    return 0
  done
}

start_daemon() {
  if [ -f "${RUNDIR}/${APPNAME}.pid" ]; then
    echo "Process alive"
    exit 1
  fi
  open_web_port
  ARGS="--config ${APP_CONFIG}"

  /sbin/start-stop-daemon --start --quiet --oknodo --background --pidfile ${RUNDIR}/${APPNAME}.pid -m --exec ${APP_DIR}/${APPNAME} ${OPTION} -- $ARGS

  check_process running
  ret=$?
  if [ "$ret" = 0 ]; then
    echo "change $APPNAME status as running"
    sed -i 's/<status>stopped/<status>running/g' $APP_INFO_FILE
    /mnt/plugin/make_plugin_info.sh
  fi
}

stop_daemon() {

  if [ -f "${RUNDIR}/${APPNAME}.pid" ]; then
    /sbin/start-stop-daemon --stop --retry 5 --pidfile ${RUNDIR}/${APPNAME}.pid
    if [ -f "${RUNDIR}/${APPNAME}.pid" ]; then
      rm -f ${RUNDIR}/${APPNAME}.pid
    fi

    if [ "$SECOND_ARG" != "fwupdate" ]; then
      check_process stop
      ret=$?
      if [ "$ret" = 0 ]; then
        echo "change $APPNAME status as stop"
        sed -i 's/<status>running/<status>stopped/g' $APP_INFO_FILE
        /mnt/plugin/make_plugin_info.sh
      fi
    fi
  fi
}
if [ "$SECOND_ARG" = "booting" ]; then
  echo "start ${APPNAME} during booting"
  sleep 20
fi

case "$1" in
  start)
    echo "Starting ${APPNAME}..."
    start_daemon
    ;;
  stop)
    echo "Stopping ${APPNAME}..."
    stop_daemon
    ;;
  restart)
    echo "Restarting ${APPNAME}..."
    stop_daemon
    sleep 1
    start_daemon
    ;;
  *)
    echo -e "Usage: $0 start|stop|restart"
   ;;
esac

exit 0
