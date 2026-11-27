/*
 * Compass plug-in API: definitions shared by every service (libcompass.so.1)
 *
 * Service headers: compass_video.h, compass_meta.h, compass_event.h, compass_stream.h, compass_osd.h,
 * compass_config.h, compass_audio.h, compass_audio_out.h. Each service
 * connects to ipnc on its own in the background and reconnects by itself; one library thread serves all of them.
 *
 * Rules for every service:
 *   - All functions return COMPASS_OK (0) or a negative COMPASS_E_* code.
 *   - Every struct starts with struct_size. Set it to sizeof(the struct) before passing the struct,
 *     also for structs the library fills (frame, info, stats). The library reads and writes only
 *     that many bytes, so an application keeps working with a newer libcompass.so.1. On return,
 *     struct_size tells how many bytes the library filled.
 *   - A handle may be used from several threads. Its close function waits for calls that are
 *     still running on other threads (they return quickly); calling anything with the handle
 *     after close has returned is not allowed.
 *   - The library thread blocks all signals: signal handlers always run on application threads.
 */
#ifndef COMPASS_H_
#define COMPASS_H_

#include <stdint.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

#define COMPASS_VERSION          0x010300            /* libcompass 1.3.0 (1.1: compass_stream, compass_osd; 1.2: compass_config; 1.3: compass_audio, compass_audio_out) */

/* errors */
#define COMPASS_OK               0
#define COMPASS_E_INVAL         -1   /* bad argument (e.g. struct_size not set), or the handle is closing */
#define COMPASS_E_NOMEM         -2
#define COMPASS_E_TIMEOUT       -3   /* nothing (new frame, answer) within the timeout */
#define COMPASS_E_NOT_CONNECTED -4   /* ipnc service not reachable (retrying)         */
#define COMPASS_E_SUSPENDED     -5   /* the stream stopped (restarting or not started) */
#define COMPASS_E_STALE         -6   /* frame belongs to a stopped stream             */
#define COMPASS_E_SIZE          -7   /* destination buffer too small                  */
#define COMPASS_E_VERSION       -8   /* ipnc speaks an incompatible protocol version  */
#define COMPASS_E_SYSTEM        -9   /* system call failed / unexpected ipnc answer   */
#define COMPASS_E_BUSY         -10   /* too many requests in flight, try again        */
#define COMPASS_E_NOT_SUPPORTED -11  /* this ipnc does not support the request        */
#define COMPASS_E_FULL         -12   /* ipnc refused: too many plug-ins use this service (retrying) */
#define COMPASS_E_REFUSED      -13   /* ipnc refused the connection for another reason (retrying)  */
#define COMPASS_E_LIMIT        -14   /* ipnc refused: a size, count or memory limit of the service was exceeded */

const char *compass_strerror(int err);

#ifdef __cplusplus
}
#endif

#endif /* COMPASS_H_ */
