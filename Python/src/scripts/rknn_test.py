import os
import platform
import sys

from rknnlite.api import RKNNLite


def main() -> int:
    # NOTE:
    # - When running *on the RK356x device itself* (Linux aarch64/armv7l), you should NOT
    #   pass `target=...`. `target=None` (default) means "NPU inside".
    # - Passing `target='rk3568'` is primarily for running on a *host PC* and connecting
    #   to the board via adb/ntb. That host-side runtime is typically x86_64-only, which
    #   results in: "Unsupported run platform: Linux aarch64" on the board.
    machine = platform.machine()
    system = platform.system()
    print(f"Host platform: {system} {machine}")

    # Keep user's previous behavior, but avoid clobbering LD_LIBRARY_PATH unless needed.
    # If you need to override it for your image, uncomment the next line.
    # os.environ['LD_LIBRARY_PATH'] = '/usr/lib'

    rknn = RKNNLite()

    model_path = '/home/radxa/project/acu_sed/models/model_logmel_in_96x64.rknn'
    ret = rknn.load_rknn(model_path)
    if ret != 0:
        print(f"RKNN model load failed: {model_path} (ret={ret})")
        return ret

    if machine in ("aarch64", "armv7l"):
        ret = rknn.init_runtime()
    else:
        # If you are on a PC, specify the connected target SoC.
        ret = rknn.init_runtime(target='rk3568')

    if ret == 0:
        print('NPU Init Success!')
    else:
        print(f'NPU Init Failed! (Error code: {ret})')
        return int(ret)

    try:
        devices = rknn.list_devices()
        print("연결된 장치 리스트:", devices)
    except Exception as exc:
        # list_devices is optional depending on runtime mode/version.
        print(f"list_devices failed/unsupported: {exc}")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
