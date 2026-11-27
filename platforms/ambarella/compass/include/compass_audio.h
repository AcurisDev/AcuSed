/*
 * Compass Audio client API
 *
 * Receives the camera's microphone audio: PCM at the rate the plug-in asks for (8, 16 or 48 kHz) and,
 * optionally, the camera's encoded audio (G.711, AAC) as the camera's streams carry it. For sound analytics,
 * recording or forwarding audio.
 *
 *   compass_audio_open()      start; connects (and reconnects) in the background
 *   compass_audio_acquire()   wait for the next chunk, in order, on the caller's own thread
 *   compass_audio_release()   give it back
 *   compass_audio_close()     stop
 *
 * ipnc converts the capture to the rate the plug-in asked for; the plug-in never resamples. The library can
 * turn the PCM into mono (opts.mono). Every PCM chunk holds 100 ms: 800, 1600 or 4800 frames at 8, 16 or 48 kHz.
 * Encoded chunks follow the camera encoder's frames; AAC chunks are not fixed at 100 ms.
 *
 * Chunks are delivered in order and never waited for: when the plug-in falls behind, the oldest chunks it did
 * not take yet are dropped, and the next chunk it gets carries COMPASS_AUDIO_GAP (fill the hole with silence or
 * restart an analysis there). Chunks ipnc skipped because this plug-in was behind also come with the flag.
 *
 * The audio is the camera's: input source, gain and codec are the camera's audio settings (web page), the
 * plug-in cannot change them. When they change the capture restarts: compass_audio_acquire() returns
 * COMPASS_E_SUSPENDED for a moment, then chunks of a new generation follow. Encoded audio (G.711, AAC) follows
 * the camera's audio on/off: while audio is off no encoded chunk comes (info.available), PCM keeps coming.
 *
 * Several plug-ins, and several handles of one plug-in, can receive audio at the same time, each with its own rate,
 * kinds and mono mode: ipnc makes each rate once per chunk and hands it to every handle that asked for it, and a
 * plug-in that falls behind or dies only loses its own chunks. At most 16 handles are connected in total (all
 * plug-ins together); another handle opens but waits with COMPASS_E_FULL (acquire / info.conn_error) until one
 * closes.
 *
 * Functions returning int return COMPASS_OK (0) or a negative COMPASS_E_* code. get_info returning OK means
 * the snapshot was read; check info.conn_error separately. Common rules are in compass.h.
 */
#ifndef COMPASS_AUDIO_H_
#define COMPASS_AUDIO_H_

#include "compass.h"

#ifdef __cplusplus
extern "C" {
#endif

/* connection / capture state */
typedef enum {
  COMPASS_AUDIO_DISCONNECTED = 0,    /* connecting to ipnc                                  */
  COMPASS_AUDIO_WAITING,             /* connected, no chunk yet                             */
  COMPASS_AUDIO_STREAMING,           /* chunks are coming                                   */
  COMPASS_AUDIO_SUSPENDED,           /* capture stopped, e.g. while restarting               */
} compass_audio_state_t;

/* kinds: opts.want bits, compass_audio_info_t.available bits, compass_audio_frame_t.kind */
#define COMPASS_AUDIO_PCM          0x1   /* S16LE interleaved, rate and channels in the frame          */
#define COMPASS_AUDIO_G711         0x2   /* G.711 mu-law, 8 kHz mono, when the camera encodes G.711     */
#define COMPASS_AUDIO_AAC          0x4   /* AAC ADTS frames, when the camera encodes AAC                */

/* PCM rates the camera offers: compass_audio_info_t.rates bits */
#define COMPASS_AUDIO_RATE_8K      0x1
#define COMPASS_AUDIO_RATE_16K     0x2
#define COMPASS_AUDIO_RATE_48K     0x4

/* PCM to mono, done by the library: opts.mono */
#define COMPASS_AUDIO_MONO_OFF     0     /* the device's channels (stereo)                     */
#define COMPASS_AUDIO_MONO_LEFT    1     /* left channel only (as the camera's G.711 stream)   */
#define COMPASS_AUDIO_MONO_MIX     2     /* (left + right) / 2                                 */

/* audio input: compass_audio_info_t.input */
#define COMPASS_AUDIO_IN_UNKNOWN   0
#define COMPASS_AUDIO_IN_DMIC      1     /* built-in digital microphone */
#define COMPASS_AUDIO_IN_CODEC_MIC 2     /* analog microphone           */
#define COMPASS_AUDIO_IN_LINE      3     /* line in                     */

/* compass_audio_frame_t.flags */
#define COMPASS_AUDIO_GAP          0x1   /* chunks before this one (of its kind) were dropped */

#define COMPASS_AUDIO_QUEUE_DEFAULT 32   /* chunks the library keeps until compass_audio_acquire() (3.2 s) */
#define COMPASS_AUDIO_QUEUE_MAX     256

typedef struct compass_audio compass_audio_t;

typedef struct {
  uint32_t    struct_size;             /* sizeof(compass_audio_opts_t) */
  const char *name;                    /* plug-in name shown in ipnc logs (NULL: unnamed) */
  uint32_t    want;                    /* COMPASS_AUDIO_PCM / _G711 / _AAC bits (0: COMPASS_AUDIO_PCM) */
  uint32_t    sample_rate;             /* PCM rate: 0 = the camera's capture rate, else 8000, 16000 or 48000: the
                                          capture rate or a lower one that divides it (info rates); the camera
                                          does not upsample, another rate is refused (COMPASS_E_REFUSED) */
  uint32_t    source;                  /* 0: the camera's audio input */
  uint32_t    queue;                   /* chunks kept until acquired, 0: COMPASS_AUDIO_QUEUE_DEFAULT, at most
                                          COMPASS_AUDIO_QUEUE_MAX. When it is full the oldest chunk is dropped */
  uint32_t    mono;                    /* COMPASS_AUDIO_MONO_* */
} compass_audio_opts_t;

typedef struct {
  uint32_t       struct_size;
  uint32_t       kind;                 /* COMPASS_AUDIO_PCM, _G711 or _AAC */
  const uint8_t *data;                 /* read-only, valid until compass_audio_release() */
  uint32_t       size;                 /* bytes */
  uint32_t       frames;               /* PCM: frames (samples per channel); encoded: 0 */
  uint32_t       sample_rate;
  uint32_t       channels;             /* 1 with opts.mono */
  uint32_t       seq;                  /* chunks of this kind published by ipnc (a jump: chunks were dropped) */
  uint32_t       flags;                /* COMPASS_AUDIO_GAP */
  uint32_t       generation;           /* changes when the capture restarts */
  uint64_t       ts_mono_ns;           /* CLOCK_MONOTONIC of the first sample (ipnc's clock, same as video frames) */
  void          *priv;                 /* library use */
} compass_audio_frame_t;

typedef struct {
  uint32_t struct_size;
  compass_audio_state_t state;
  uint32_t device_rate;                /* capture rate of the camera (0: not known yet) */
  uint32_t sample_rate;                /* PCM rate this handle gets */
  uint32_t rates;                      /* COMPASS_AUDIO_RATE_* the camera offers */
  uint32_t channels;                   /* PCM channels this handle gets (1 with opts.mono) */
  uint32_t chunk_frames;               /* PCM frames per chunk */
  uint32_t available;                  /* COMPASS_AUDIO_* kinds the camera produces now */
  uint32_t input;                      /* COMPASS_AUDIO_IN_* */
  uint32_t generation;
  int32_t  conn_error;                 /* why the connection is down: COMPASS_E_NOT_CONNECTED, COMPASS_E_FULL,
                                          COMPASS_E_VERSION, COMPASS_E_REFUSED; COMPASS_OK while connected */
  uint32_t aac_rate;                   /* AAC encoder rate, 0 = unknown; available tells whether AAC is produced */
} compass_audio_info_t;

typedef struct {
  uint32_t struct_size;
  uint64_t received;                   /* chunks received from ipnc */
  uint64_t acquired;                   /* chunks returned by compass_audio_acquire() */
  uint64_t server_dropped;             /* chunks ipnc skipped because this plug-in was behind */
  uint64_t queue_dropped;              /* chunks dropped because the queue was full */
  uint64_t gaps;                       /* chunks delivered with COMPASS_AUDIO_GAP */
  uint64_t bytes;                      /* bytes received */
  uint64_t reconnects;
  uint32_t chunks_x1000;               /* measured receive rate over the last second (10000 = 10 per second) */
  uint32_t reserved;
} compass_audio_stats_t;

/* opts may be NULL (PCM at the capture rate). Returns immediately; the connection is made in the background.
   COMPASS_E_INVAL: struct_size too small, unknown want bits, a sample_rate other than 0, 8000, 16000, 48000,
   queue above COMPASS_AUDIO_QUEUE_MAX or an unknown mono mode. */
int  compass_audio_open(compass_audio_t **out, const compass_audio_opts_t *opts);
/* Stops; waits for calls still running on other threads (a waiting acquire returns at once).
   Chunks not released yet become invalid. */
void compass_audio_close(compass_audio_t *a);
/* Wait up to timeout_ms (-1: forever) for the next chunk. Set frame->struct_size first.
   On COMPASS_OK the chunk must be given back with compass_audio_release(); chunks held beyond 16 at once take
   their buffers from the queue (it keeps fewer chunks). When none comes the result tells
   why: COMPASS_E_TIMEOUT (streaming, nothing new), COMPASS_E_SUSPENDED (capture stopped or not started), or
   the connection error (COMPASS_E_NOT_CONNECTED, COMPASS_E_FULL, COMPASS_E_VERSION, COMPASS_E_REFUSED). */
int  compass_audio_acquire(compass_audio_t *a, compass_audio_frame_t *frame, int timeout_ms);
void compass_audio_release(compass_audio_t *a, compass_audio_frame_t *frame);
/* Set info->struct_size / stats->struct_size first. */
int  compass_audio_get_info(compass_audio_t *a, compass_audio_info_t *info);
int  compass_audio_get_stats(compass_audio_t *a, compass_audio_stats_t *stats);

#ifdef __cplusplus
}
#endif

#endif /* COMPASS_AUDIO_H_ */
