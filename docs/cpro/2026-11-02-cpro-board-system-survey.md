# CPro CCTV 개발 보드 시스템 조사

- 조사일: 2026-11-02
- 대상: 사용자가 개발 중인 CPro CCTV 보드
- 목적: Go 프로젝트 포팅을 위한 자원 확인 및 현재 서비스·자동 시작 구조 파악
- 조사 방식: SSH root 로그인 후 파일·프로세스·소켓·로그를 읽기 전용으로 확인
- 변경 사항: 서비스 시작·중지·재시작, 설정 수정, 파일 배포, 재부팅은 수행하지 않음
- 시점 제한: 자원 사용량, PID, 포트, 실행 상태는 조사 당시 값이다.

## 1. 접속 정보와 확인된 시스템 정보

| 항목 | 확인 결과 |
|---|---|
| 보드 별칭 | cpro 보드 |
| IP 주소 | `192.168.100.187` |
| SSH 포트 | TCP `22` |
| SSH 계정 | `root` |
| 인증 | 제공받은 비밀번호로 로그인 성공. 비밀번호는 본 문서에 기록하지 않음 |
| 로그인 권한 | `uid=0(root) gid=0(root) groups=0(root)` |
| 호스트명 | `IPNC-000DF121F708` |
| 커널 | `6.12.85-cip22` |
| 커널 빌드 문자열 | `#1 SMP PREEMPT Thu Oct 1 15:48:12 KST 2026` |
| 아키텍처 | `aarch64`, 64비트 |
| 배포판 | `Ambarella Cooper Linux CV72 (2.5.4)` |
| `/etc/os-release` | `NAME=Cooper`, `ID=CV72`, `VERSION=2.5.4` |

사용자는 앞으로 “cpro 보드”에 연결하라고 요청하면 SSH로 연결하여 요청한 명령을 수행하도록 허가했다. 이는 요청 범위의 접속·명령 실행에 대한 허가이며, 관련 없는 변경이나 파괴적 작업에 대한 포괄적 허가는 아니다.

## 2. CPU와 메모리

### CPU

- `/proc/cpuinfo`에 논리 CPU `0`, `1`이 표시됨: 2코어 확인.
- `uname -m`: `aarch64`
- `getconf LONG_BIT`: `64`
- CPU implementer: `0x41`
- CPU architecture: `8`
- CPU variant: `0x4`
- CPU part: `0xd0b`
- CPU revision: `1`
- BogoMIPS: 각 코어 `100.00` — 실제 클럭이나 처리 성능을 뜻하지 않음.
- Features: `fp asimd evtstrm aes pmull sha1 sha2 crc32 atomics fphp asimdhp cpuid asimdrdm lrcpc dcpop asimddp`
- 실제 동작 클럭과 부하별 성능은 조사하지 않음.

### RAM

`free -m` 결과. 아래 단위는 명령이 출력한 MiB 기준이다.

| 항목 | 값 |
|---|---:|
| 전체 | 1,750 MiB |
| 사용 | 271 MiB |
| free | 1,365 MiB |
| shared | 20 MiB |
| buff/cache | 113 MiB |
| available | 1,432 MiB |
| Swap | 0 MiB |

`available`은 커널이 추정하는 추가 사용 가능 메모리이다. Go 프로그램의 실제 상주 메모리, 최대 부하, 영상분석 동시 실행 시 여유는 별도 실행 검증이 필요하다.

조사 후반 `uptime` 출력은 `up 4:14`, load average `1.51, 1.64, 1.62`였다. 보드 표시 시각은 `07:13:25`였으며, 보드 시계·타임존의 정확성은 검증하지 않았다. 로그에는 Oct 8과 Nov 2가 함께 나타나므로 로그 날짜만으로 부팅 시점을 단정하지 않는다.

## 3. 저장장치와 파일시스템

### 내부 블록 장치

- 주 저장장치: `/dev/mmcblk0`
- `/proc/partitions` 크기: `3,817,472 KiB` = 약 `3.64 GiB`
- `/sys/block/mmcblk0/device/name`: `S40004`
- `mmcblk0boot0`, `mmcblk0boot1`: 각각 `4,096 KiB`
- 전체 블록 장치 크기는 배포 가능한 여유 공간과 다르다. 이미 부트·펌웨어·데이터 파티션으로 분할되어 있다.

| 파티션 | 크기(KiB) | 이번 조사에서 확인된 용도 |
|---|---:|---|
| mmcblk0p1 | 128 | 미확인 |
| mmcblk0p2 | 1,152 | 미확인 |
| mmcblk0p3 | 896 | 시작 스크립트에서 일반 모드 환경 장치로 참조 |
| mmcblk0p4 | 896 | 미확인 |
| mmcblk0p5 | 16,384 | 미확인 |
| mmcblk0p6 | 1,048,576 | 미확인 |
| mmcblk0p7 | 896 | 미확인 |
| mmcblk0p8 | 16,384 | 미확인 |
| mmcblk0p9 | 1,048,576 | 루트 관련 커널 저널 스레드 관찰. 루트 장치와의 직접 매핑은 미검증 |
| mmcblk0p10 | 1,048,576 | `/mnt/plugin` |
| mmcblk0p11 | 131,072 | `/mnt/nand` |
| mmcblk0p12 | 131,072 | `/log` |
| mmcblk0p13 | 32,768 | 미확인 |
| mmcblk0p14 | 340,096 | 미확인 |

마운트되지 않은 파티션도 미사용 공간으로 간주하면 안 된다. 파티션별 실제 이미지·복구 용도는 조사하지 않았다.

### 영구 파일시스템

`df -h`의 M 값을 편의상 MiB로 표시했다. 파일시스템 예약 블록 등으로 전체에서 사용량을 뺀 값과 available이 다를 수 있다.

| 장치 | 마운트 | 전체 | 사용 | available | 사용률 | 형식·상태 |
|---|---|---:|---:|---:|---:|---|
| `/dev/root` | `/` | 1,005.9 MiB | 428.3 MiB | 527.2 MiB | 45% | ext4, **읽기 전용** |
| `/dev/mmcblk0p10` | `/mnt/plugin` | 973.4 MiB | 244.4 MiB | 661.8 MiB | 27% | ext4, 읽기·쓰기 |
| `/dev/mmcblk0p11` | `/mnt/nand` | 114.5 MiB | 1.1 MiB | 104.4 MiB | 1% | ext4, 읽기·쓰기 |
| `/dev/mmcblk0p12` | `/log` | 114.5 MiB | 1.7 MiB | 103.8 MiB | 2% | ext4, 읽기·쓰기 |

`/mnt/plugin`의 주요 표시 항목:

- `vca`: `du -sh` 기준 약 `145.3M`
- `yuv_resol`: `4.0K`
- `pre_startup.sh`, `post_startup.sh`, `make_plugin_info.sh`, `plugin_factory_reset.sh` 등 공통 연결 파일
- `du`는 `/mnt/plugin/*`만 조사했으므로 숨김 디렉터리는 포함하지 않았다. 이 값의 합계로 파일시스템 전체 사용량을 설명할 수는 없다.

### RAM 기반 마운트

| 마운트 | 형식 | 표시 전체 크기 | 조사 당시 사용량 |
|---|---|---:|---:|
| `/dev` | devtmpfs | 842.7 MiB | 0 |
| `/tmp` | tmpfs | 875.2 MiB | 18.7 MiB |
| `/dev/shm` | tmpfs | 875.2 MiB | 20.0 KiB |
| `/run` | tmpfs | 875.2 MiB | 288.0 KiB |
| `/var/tmp` | tmpfs | 875.2 MiB | 18.7 MiB |
| `/var/log` | tmpfs | 875.2 MiB | 18.7 MiB |
| `/opt/sock` | tmpfs | 875.2 MiB | 18.7 MiB |
| `/var` | tmpfs | 875.2 MiB | 18.7 MiB |
| `/firmware` | tmpfs | 875.2 MiB | 0 |

이 공간은 영구 배포 위치로 사용하면 안 된다. 각 tmpfs의 표시 용량을 합산해 실제 RAM 용량으로 해석해서도 안 된다. 동일 사용량이 반복되는 마운트들의 구체적인 공유·바인드 관계는 별도 확인하지 않았다.

## 4. Go 프로젝트 포팅 관점

- 사용자는 이미 해당 보드에서 Go 프로그램을 실행해본 적이 있다고 설명했다. 어떤 프로젝트·버전·빌드 옵션인지는 이번 조사에서 확인하지 않았다.
- 타깃 OS·아키텍처는 Linux/ARM64이다.
- `command -v go`는 경로를 출력하지 않았다. 현재 PATH에서 Go 컴파일러가 발견되지 않았다는 의미이며, 파일시스템 전체에 도구가 없음을 증명하지는 않는다.
- `ldd --version`: GNU libc `2.42`.
- 바이너리·설정 파일 배포 후보는 현재 쓰기 가능하고 약 662 MiB가 남은 `/mnt/plugin`이다.
- `/`는 읽기 전용이며, `/tmp`·`/var`는 RAM 기반이다.
- 순수 Go인지, cgo·외부 공유 라이브러리·장치 SDK 의존성이 있는지에 따라 배포 요구사항이 달라진다. 프로젝트를 조사하거나 새 빌드를 시험하지 않았다.
- 메모리 누수, 최대 부하, Swap 없는 상황에서의 OOM, 재시작·재부팅 복구는 검증하지 않았다.

## 5. 부팅 및 서비스 관리 구조

### PID 1과 실행 순서

- PID 1: `init`
- `/sbin/init` → `/usr/sbin/busybox`
- systemd 대신 BusyBox init과 `/etc/inittab`을 사용한다.
- `/etc/init.d/rcS`가 `/etc/init.d/S??*`를 이름 순으로 순회하며 `start` 인수를 넘긴다.
- `.sh` 확장자 항목은 서브셸에서 source하며, 다른 항목은 별도 프로세스로 실행한다.
- 스크립트가 존재하는 것과 데몬이 계속 실행되는 것은 구분해야 한다.

`/etc/inittab`의 주요 활성 항목:

1. `/bin/mount -t proc proc /proc`
2. `/bin/mount -t tmpfs tmpfs /tmp`
3. `/bin/sh /etc/ambrwfs`
4. `/bin/mount -a`
5. `/etc/init.d/rcS`
6. `/sbin/getty -L ttyS0 115200 vt100`을 `respawn`으로 유지

종료 시에는 존재하고 실행 가능한 경우 `/etc/init.d/cm3-rpmsg-shutdown`을 실행한 뒤, `umount -a -r`과 `swapoff -a`를 호출하도록 되어 있다. 해당 종료 훅은 조건부이며 실제 파일 존재·실행 여부는 확인하지 않았다.

### 자동 시작 스크립트 전체 목록

| 스크립트 | 코드에서 확인한 역할 | 현재 상태·주의 |
|---|---|---|
| S10syscfg | `/etc/sysctl.d/*.conf` 적용 | 일회성 초기화 |
| S11init | 루트 크기 조건 검사, 기본 하드웨어 드라이버 로드 | 일회성 초기화 |
| S12udev | udev 실행, 장치 이벤트, mount | `udevd` 실행 중 |
| S13fuse | FUSE 모듈·fusectl 마운트 | 초기화 작업, 별도 데몬 아님 |
| S13load-private-driver | Ethernet·입력·MMC·USB·오디오·cavalry 등 드라이버 | 일회성 초기화 |
| S14dsp-monitor | IAV 초기화 후 DSP 감시 데몬 | 실행 중 |
| S15device-tree | 현재 코드의 start는 echo만 수행 | 별도 데몬 없음 |
| S16setdll | 보드 모델 판별·출력 | 확인한 코드에 상주 데몬 없음 |
| S19mount | nand·log 마운트, 읽기 전용 루트용 FS 설정 | 관련 마운트 확인 |
| S20urandom | 난수 시드 읽기·저장 시도 | 읽기 전용 루트에서는 저장 경로가 제한될 수 있음 |
| S30dbus | 시스템 D-Bus | 실행 중 |
| S40network | MAC 관련 설정 및 ifup | DHCP 클라이언트 실행 중 |
| S80pulseaudio | 시스템 PulseAudio | 실행 중 |
| S90ipnc | 카메라 및 플러그인 주 시작 흐름 | 아래 상세 참조 |
| S91swwatchdog | `/usr/bin/swwatchdog` 시작 | 파일 존재, 현재 프로세스 없음 |
| S92video.fcgi | 영상 FastCGI | 실행 중 |
| S93autoupdate | `/usr/bin/autoupdate` 시작 | 파일 존재, 현재 프로세스 없음 |
| S94ptz.fcgi | PTZ FastCGI | 실행 중 |
| S95camTest.fcgi | 카메라 테스트 FastCGI | 실행 중 |
| S97hlsd | 설정 생성 후 HLS 데몬 실행 | 실행 중 |

`/etc/init.d`에는 `lighttpd`, `nfs-kernel-server`, `open-iscsi.sh` 등 보조 스크립트도 있다. 이름이 `S??*`에 해당하지 않으므로 rcS가 직접 자동 순회하는 항목은 아니다. 다른 코드에서 호출될 가능성과 현재 실행 여부를 따로 확인해야 한다.

### S90ipnc 주요 흐름

1. 장치 모델을 판별하여 모델별 GPIO·Ethernet·오디오·PWM·NVMe 등의 조건부 설정 수행.
2. `/root/hwtest_startup.sh`가 존재하고 성공하면 이후 기본 흐름을 생략하는 조건이 있음. 이번 조사에서 해당 파일은 발견되지 않음.
3. `/etc/init.d/preStartPlugin.sh` 호출.
4. `/root/f2b`, `syslogd -S -s 100 -b 8` 실행.
5. 일반 실행 분기에서 `/root/ipnc` 실행, 이후 `/root/uploader` 실행.
6. `/root/diag.sh` 결과를 임시 diagnostics JSON으로 생성.
7. `/tmp/ipncIsRunning` 파일을 최대 120초 기다림.
8. 카메라 준비 확인 후 `/etc/init.d/postStartPlugin.sh` 호출.
9. `/sbin/iscsid`가 있으면 조건부 iSCSI 스크립트를 실행하도록 되어 있음. 조사에서는 해당 파일이 발견되지 않았고 iscsid도 실행되지 않았음.
10. `/root/Thread_Priority_nice.sh`로 실행 우선순위 설정.

스크립트에는 NFS 부팅 및 SD카드 로그 저장 등의 조건부 분기도 있다. 모든 모델별 분기가 이 보드에서 실제로 실행되었다고 판단한 것은 아니다.

## 6. 플러그인 자동 시작 구조

### 공통 흐름

```text
BusyBox init
  -> /etc/init.d/rcS
     -> S90ipnc
        -> preStartPlugin.sh
           -> /mnt/plugin/pre_startup.sh
              -> 각 플러그인 디렉터리/pre_startup.sh
        -> ipnc 및 uploader
        -> ipnc 준비 파일 대기
        -> postStartPlugin.sh
           -> /mnt/plugin/post_startup.sh start booting
              -> 각 플러그인 디렉터리/post_startup.sh start booting
```

현재 공통 스크립트는 다음 심볼릭 링크다.

- `/mnt/plugin/pre_startup.sh` → `/etc/init.d/default_pre_startup.sh`
- `/mnt/plugin/post_startup.sh` → `/etc/init.d/default_post_startup.sh`

**주의:** `preStartPlugin.sh`와 `postStartPlugin.sh`는 해당 공통 경로가 심볼릭 링크가 아니면 제거한 뒤 기본 링크를 재생성한다. 따라서 공통 파일을 일반 파일로 덮어써 Go 시작 명령을 넣으면 다음 부팅 때 사라질 수 있다.

기본 스크립트는 `/mnt/plugin` 바로 아래의 일반 표시 디렉터리를 순회하여 각각의 훅을 호출한다. Go 앱은 별도 하위 디렉터리에 배치하고 기존 인터페이스를 따르는 방식이 후보이며, 아직 구성·실행·재부팅 검증은 하지 않았다. 숨김 디렉터리나 훅 없는 디렉터리의 처리를 포함한 현재 구현 특성도 배포 시 고려해야 한다.

### VCA 플러그인

- 경로: `/mnt/plugin/vca`
- pre 훅: 웹·설정·CGI 링크 준비, 설정 기본값 보완, 플러그인 정보 생성 등.
- 영구 설정 경로로 `/mnt/plugin/.config/vca-cored` 사용.
- post 훅: `web/info.dat`에서 running 상태를 확인한 경우 `script/startapp.sh` 실행.
- 현재 주 실행 파일: `vca_core_app --objecttracker`.
- 함께 실행 중: `vcaEvent`, `audio-out`, `restart_vca.sh`.
- `startapp.sh`에는 얼굴 인식 관련 FastCGI 시작 경로도 있으나 조건부이며, 이번 프로세스 목록에서는 해당 별도 프로세스가 확인되지 않았다.
- `restart_vca.sh`는 약 1초 주기로 특정 재시작 표시 파일과 프로세스 상태를 확인하며, 180회 주기로 info.dat 유효성을 검사한다. 무조건적인 단순 프로세스 재실행 루프와는 구분해야 한다.

VCA pre 훅에는 localhost의 TCP 8080·8081을 허용하고 나머지 접근을 DROP하는 iptables 명령이 있으나, **현재 `iptables -S`에서는 해당 규칙이 보이지 않았다.** 스크립트 내용과 현재 방화벽 상태가 일치한다고 가정하면 안 된다.

## 7. 현재 실행 중인 사용자 공간 서비스

커널 스레드, 이번 조사 SSH 세션·셸·진단 명령은 아래에서 제외했다. PID는 조사 당시 값이다. “실행 중”은 프로세스 존재를 의미하며 모든 기능의 정상 동작을 검증한 것은 아니다.

| PID | 프로세스 | 확인된 기능·경로 |
|---:|---|---|
| 132 | udevd | `/usr/lib/udev/udevd --daemon --children-max=4` |
| 219 | dsp_monitor_service | DSP 감시 |
| 311 | dbus-daemon | 시스템 D-Bus |
| 353 | pulseaudio | `/usr/bin/pulseaudio --system -D` |
| 520 | f2b | `/root/f2b`; 세부 기능 미확인 |
| 522 | syslogd | `-S -s 100 -b 8` |
| 557 | ipnc | `/root/ipnc`; 카메라 본체·RTSP·내부 IPC |
| 561 | uploader | `/root/uploader`; 업그레이드 서버 소켓 |
| 662 | system_command | `/root/system_command`; 세부 구현 미확인 |
| 733 | udhcpc | eth0 DHCP 클라이언트 |
| 847 외 | lighttpd | 주 프로세스와 자식 포함 총 33개 |
| 849, 897 | php-cgi | `/etc/php/php.ini` 사용, 총 2개 |
| 850 | device_service | `/root/web/onvif/device_service`; lighttpd 자식 |
| 924 | video.fcgi | `/root/web/cgi-bin/video.fcgi` |
| 939 | ptz.fcgi | `/root/web/cgi-bin/ptz.fcgi` |
| 943 | avahi-daemon | `IPNC-000DF121F708.local` |
| 957 | camTest.fcgi | `/root/web/cgi-bin/camTest.fcgi` |
| 983 | hlsd | `/usr/bin/hlsd` |
| 984 | getty | 시리얼 ttyS0, 115200 |
| 1130 | vca_core_app | `/mnt/plugin/vca/bin/vca_core_app --objecttracker` |
| 1140 | restart_vca.sh | VCA 상태·재시작 감시 셸 |
| 1589 | vcaEvent | `/mnt/plugin/vca/bin/vcaEvent` |
| 1593 | audio-out | `/mnt/plugin/vca/bin/audio-out` |
| 3312 | sshd | `/usr/sbin/sshd` 리스너 |

lighttpd의 33개 항목은 `/proc`에서 서로 다른 PID·Tgid와 자식 관계로 확인되었다. 단순히 하나의 프로세스 내부 스레드를 33개로 센 결과는 아니다. 이 프로세스 수가 설정상 적정한지는 별도 분석하지 않았다.

### 일부 프로세스의 메모리 스냅샷

| 프로세스 | VmRSS(KiB) | 스레드 수 |
|---|---:|---:|
| ipnc | 172,564 | 73 |
| vca_core_app | 66,140 | 41 |
| uploader | 14,044 | 4 |
| pulseaudio | 10,228 | 3 |
| vcaEvent | 9,416 | 22 |
| f2b | 7,956 | 2 |
| udevd | 7,140 | 1 |
| device_service | 5,428 | 1 |
| sshd(리스너) | 5,332 | 1 |
| lighttpd(주 프로세스만) | 3,288 | 1 |
| system_command | 2,344 | 1 |
| dbus-daemon | 2,112 | 1 |
| audio-out | 2,012 | 3 |
| dsp_monitor_service | 1,360 | 3 |
| restart_vca.sh | 892 | 1 |
| syslogd | 548 | 1 |
| udhcpc | 496 | 1 |

RSS에는 프로세스 간 공유 페이지가 중복될 수 있다. 이 값을 합산하여 시스템 전체 실제 사용량이나 고유 메모리 사용량으로 해석하지 않는다. lighttpd 전체 자식과 PHP 전체의 합계는 계산하지 않았다.

## 8. TCP·UDP 리스닝 포트

`ss` 출력 대신 `netstat -lntup`으로 확인했다. `0.0.0.0`은 모든 로컬 IPv4 인터페이스 바인딩을 의미한다. 보드 외부에서 각 포트에 실제로 접속되는지, 프로토콜 요청이 정상 처리되는지는 별도 시험하지 않았다.

### 모든 IPv4 인터페이스에 바인딩

| 프로토콜 | 포트 | PID/프로세스 | 용도 확인 수준 |
|---|---:|---|---|
| TCP | 22 | 3312/sshd | SSH 로그인 성공 |
| TCP | 80 | 847/lighttpd | 웹 서버 |
| TCP | 554 | 557/ipnc | RTSP용으로 판단되는 카메라 포트; 스트림 재생 미검증 |
| TCP | 6000 | 1593/audio-out | 오디오 출력 프로세스 |
| TCP | 8080 | 1130/vca_core_app | VCA 서비스, 구체 API 미확인 |
| TCP | 8082 | 847/lighttpd | 추가 웹 리스너, 경로·역할 미확인 |
| TCP | 10007 | 557/ipnc | 세부 프로토콜 미확인 |
| TCP | 10009 | 557/ipnc | 세부 프로토콜 미확인 |
| TCP | 15769 | 1130/vca_core_app | 세부 프로토콜 미확인 |
| TCP | 62000 | 983/hlsd | HLS 데몬 리스너 |
| UDP | 3702 | 557/ipnc | WS-Discovery 계열 포트, 실제 응답 미검증 |
| UDP | 40013 | 557/ipnc | 세부 프로토콜 미확인 |
| UDP | 5353 | 943/avahi-daemon | mDNS |
| UDP | 37358 | 943/avahi-daemon | 추가 UDP 소켓, 고정 포트 여부 미확인 |

### localhost 전용 TCP

| 주소 | 프로세스 |
|---|---|
| 127.0.0.1:60001 | ipnc |
| 127.0.0.1:60002 | vca_core_app |
| 127.0.0.1:60003 | ipnc |
| 127.0.0.1:60004 | ipnc |
| 127.0.0.1:60005 | ipnc |
| 127.0.0.1:61002 | ipnc |
| 127.0.0.1:61003 | ipnc |
| 127.0.0.1:61004 | vca_core_app |
| 127.0.0.1:61005 | vcaEvent |

조사 당시 목록에는 TCP 443 리스너가 표시되지 않았다. IPv6는 `/proc/net/tcp6`와 `/proc/net/udp6`가 없다는 메시지가 출력되었으므로, 본 조사 결과는 주로 IPv4를 대상으로 한다.

## 9. 유닉스 도메인 대기 소켓

| 경로 | 프로세스 |
|---|---|
| `/run/udev/control` | udevd（SEQPACKET） |
| `/run/dbus/system_bus_socket` | dbus-daemon |
| `/run/pulse/native` | pulseaudio |
| `/opt/sock/server/eventserver` | ipnc |
| `/opt/sock/server/ipcserver` | ipnc |
| `/opt/sock/server/newserver` | ipnc |
| `/opt/sock/server/upgrade_server` | uploader |
| `/tmp/php-fastcgi.socket-0` | php-cgi |
| `/tmp/onvif-fastcgi.socket-0` | device_service |
| `/tmp/video-fastcgi.socket` | video.fcgi |
| `/tmp/ptz-fastcgi.socket` | ptz.fcgi |
| `/tmp/camTest-fastcgi.socket` | camTest.fcgi |
| `/run/avahi-daemon/socket` | avahi-daemon |

## 10. 자동 시작 설정과 현재 실행 상태의 차이

| 항목 | 확인 결과 | 남은 확인 사항 |
|---|---|---|
| swwatchdog | S91 시작 항목 및 실행 파일 존재, 프로세스 없음 | 조건부 정상 종료인지 오류인지 미확인 |
| autoupdate | S93 시작 항목 및 실행 파일 존재, 프로세스 없음 | 조건부 정상 종료인지 오류인지 미확인 |
| SSH | 현재 22번에서 정상 로그인 가능 | 자동 시작 호출 경로·재부팅 후 실행 여부 미확인 |
| avahi | 현재 실행 및 서비스 등록 로그 확인 | 시작 호출 주체는 확인하지 못함 |
| lighttpd | 현재 실행, ONVIF·PHP 자식 확인 | 주 시작 호출 주체는 확인하지 못함 |
| iSCSI | iscsid 프로세스 없음, `/sbin/iscsid` 파일 미발견 | 조건부 시작 코드만 있음 |
| NFS 서버 | rpcbind·nfsd 프로세스 없음 | 보조 스크립트 존재만 확인 |
| cron | crond 프로세스 없음 | 조사한 `/etc/cron*`, `/var/spool/cron*` 등에서 항목 출력 없음 |

`/etc/rc.local`, `/etc/inetd.conf`, `/etc/xinetd.conf`는 조사한 경로에서 발견되지 않았다. `/mnt/plugin/yuv_resol`에는 조사한 pre/post 훅이 발견되지 않았다.

`/root/start_ssh.sh`에는 `/usr/sbin/sshd` 실행 코드가 있다. 하지만 `/etc/init.d`, 조사한 root 셸 파일·네트워크 훅 등의 참조에서는 이 스크립트가 부팅 때 호출되는 경로를 확인하지 못했다. S90ipnc의 `sshd -p 2222` 줄은 주석 처리되어 있으며 현재 포트 22 실행을 설명하지 않는다.

## 11. 로그와 방화벽 관찰

### 로그

- `/var/log/messages`에서 avahi 0.8 시작, eth0 IPv4 참여, 서비스 파일 `/etc/avahi/services/amba.service` 등록 성공 메시지를 확인했다.
- SSH 로그에서 `Server listening on 0.0.0.0 port 22`를 확인했다.
- 현재 개발 PC 주소 `192.168.100.50`에서 root 비밀번호 로그인 성공 기록이 있었다.
- 일부 SSH 세션에서 `/var/log/lastlog` 부재 메시지 및 logout 기록 관련 오류가 있었다. 실제 SSH 로그인·명령 실행은 성공했다.
- 지정 로그에서 swwatchdog·autoupdate 관련 원인을 확인하지 못했다. 로그가 없다는 이유로 정상 또는 장애를 단정하지 않는다.

### 현재 IPv4 filter 테이블

`iptables -S` 출력:

```text
-P INPUT ACCEPT
-P FORWARD ACCEPT
-P OUTPUT ACCEPT
-N CPRO_POLICY
```

기본 정책은 ACCEPT이며, 출력된 사용자 체인 CPRO_POLICY에는 규칙·연결이 표시되지 않았다. 이는 조사한 IPv4 filter 테이블에 대한 결과이다. NAT·다른 테이블·nftables·상위 네트워크 장비 정책까지 확인한 것은 아니다.

## 12. 다음 작업에 필요한 확인

1. 포팅할 Go 프로젝트의 바이너리 크기·사용 포트·cgo 및 외부 라이브러리 의존성 확인.
2. `/mnt/plugin/<앱명>` 아래 배포 경로와 기존 플러그인 훅 인터페이스 설계.
3. 사용 중인 80·554·6000·8080·8082·10007·10009·15769·62000 및 내부 포트와 충돌하지 않는지 확인.
4. 표준 출력·오류 로그의 저장 위치·로테이션·용량 제한 결정. `/log`도 약 104 MiB 여유로 제한적이다.
5. 앱 종료 시 재실행 방식, 종료 처리, 카메라 준비 이후 시작 여부 결정.
6. 실제 부하에서 메모리·CPU·영상 기능 동시 동작 검증.
7. 별도 승인된 재부팅 검증으로 Go 앱과 SSH의 자동 시작·장애 복구 확인.

## 13. 사용한 주요 조사 명령

아래는 조회 명령 요약이다. 시작 스크립트는 `cat`·`sed`·`grep`으로 읽었으며 실행하지 않았다.

```sh
id
hostname
uname -a
uname -m
getconf LONG_BIT
cat /etc/os-release
cat /proc/cpuinfo
free -m
df -h
cat /proc/mounts
cat /proc/partitions
cat /sys/block/mmcblk0/device/name
du -sh /mnt/plugin/*
command -v go
ldd --version
cat /proc/1/comm
ls -l /sbin/init
cat /etc/inittab
ls -la /etc/init.d
cat /etc/init.d/rcS
ps -ef
netstat -lntup
netstat -lxnp
pidof lighttpd
pidof php-cgi
iptables -S
uptime
```

추가로 `/proc/<PID>/status`의 Name·Pid·PPid·Tgid·VmRSS·Threads 필드, 플러그인 훅과 VCA 시작 스크립트, 지정 로그 내 서비스 관련 줄을 조회했다. 보드 전체 파일 검색, 전체 포트 스캔, 성능 부하 시험, 펌웨어 변경은 수행하지 않았다.
