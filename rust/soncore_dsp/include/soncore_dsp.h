#ifndef SONCORE_DSP_H
#define SONCORE_DSP_H

#pragma once

#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>

/**
 * Rate the DSP stage works at. 11,025 Hz keeps everything above ~5.5 kHz out
 * of scope, which is fine for BPM, key and timbre features.
 */
#define TARGET_RATE 11025

/**
 * Rate CLAP expects.
 */
#define EMBED_RATE 48000

/**
 * One CLAP window is 10 s.
 */
#define EMBED_WINDOW_SAMPLES ((uintptr_t)EMBED_RATE * 10)

/**
 * Number of bands in `Features::band_shares`.
 */
#define BAND_COUNT 8

/**
 * Placeholder embedding dimension (CLAP audio tower = 512).
 */
#define EMBEDDING_DIM 512

/**
 * Embedding width of the CLAP audio tower.
 */
#define DIM 512

/**
 * Result of one analysis pass. `ok == 0` means `error` is set.
 */
typedef struct SoncoreAnalysis {
  int32_t ok;
  char *error;
  int64_t duration_ms;
  uint32_t sample_rate;
  uint32_t channels;
  float bpm;
  float bpm_confidence;
  /**
   * Pitch class 0..11 (0 = C).
   */
  int32_t key_index;
  /**
   * 1 = minor, 0 = major.
   */
  int32_t key_is_minor;
  float key_confidence;
  /**
   * Camelot wheel code, e.g. "8A" (NUL-terminated, max 3 chars).
   */
  char camelot[4];
  /**
   * EBU R128 integrated loudness (LUFS).
   */
  float lufs_integrated;
  /**
   * p95 - p10 frame RMS in dB.
   */
  float dynamic_range;
  /**
   * 0..1, derived from loudness.
   */
  float energy;
  /**
   * 0..1, log-normalised spectral centroid.
   */
  float brightness;
  /**
   * 0..1 heuristic.
   */
  float acousticness;
  /**
   * 0..1 heuristic (300 Hz .. 3.4 kHz energy share).
   */
  float vocal_presence;
  /**
   * Raw spectral centroid in Hz.
   */
  float spectral_centroid;
  /**
   * 85% spectral rolloff in Hz.
   */
  float spectral_rolloff;
  /**
   * Mean zero-crossing rate per sample.
   */
  float zcr;
  /**
   * Absolute peak sample value.
   */
  float peak;
  /**
   * Relative energy per octave band (40 Hz .. 6 kHz), summing to ~1.
   * This is the timbre descriptor used by the similarity vector.
   */
  float band_shares[BAND_COUNT];
} SoncoreAnalysis;

/**
 * Analyse one audio file. Returns NULL only on allocation failure.
 *
 * # Safety
 * `path` must be a valid NUL-terminated UTF-8 C string.
 */
struct SoncoreAnalysis *soncore_analyze_track(const char *path);

/**
 * Free an analysis returned by `soncore_analyze_track`.
 *
 * # Safety
 * `ptr` must be NULL or a pointer returned by `soncore_analyze_track`, and
 * must not be freed twice.
 */
void soncore_free_analysis(struct SoncoreAnalysis *ptr);

/**
 * Width of a CLAP audio embedding.
 */
int32_t soncore_embedding_dim(void);

/**
 * 1 when the binary was compiled with ONNX Runtime support.
 */
int32_t soncore_embedding_available(void);

/**
 * Creates an embedder for `model_path` (a CLAP audio-tower ONNX file).
 *
 * Returns NULL on failure and writes a message into `err`.
 *
 * # Safety
 * `model_path` must be a NUL-terminated UTF-8 string; `err` may be NULL.
 */
void *soncore_embedder_new(const char *model_path, char *err, int32_t err_cap);

/**
 * Frees an embedder. NULL is a no-op.
 *
 * # Safety
 * `e` must come from `soncore_embedder_new` and must not be freed twice.
 */
void soncore_embedder_free(void *e);

/**
 * Embeds one audio file into `out` (capacity `out_cap` floats).
 *
 * Returns 0 on success, -1 on error, -2 when embeddings are not compiled in.
 *
 * # Safety
 * `e` must be a live embedder, `path` a NUL-terminated UTF-8 string, `out`
 * must have room for `soncore_embedding_dim()` floats, `err` may be NULL.
 */
int32_t soncore_embed_track(void *e,
                            const char *path,
                            float *out,
                            int32_t out_cap,
                            char *err,
                            int32_t err_cap);

/**
 * Creates a text-only embedder (no audio tower).
 *
 * Prompt embedding is interactive and must not queue behind background audio
 * inference, so Go keeps a second handle with its own mutex.
 *
 * # Safety
 * Both paths must be NUL-terminated UTF-8; `err` may be NULL.
 */
void *soncore_embedder_new_text(const char *model_path,
                                const char *tokenizer_path,
                                char *err,
                                int32_t err_cap);

/**
 * Loads the CLAP text tower + tokenizer for semantic prompt search.
 *
 * Returns 0 on success, -1 on error, -2 when embeddings are not compiled in.
 *
 * # Safety
 * `e` must be a live embedder; both paths must be NUL-terminated UTF-8.
 */
int32_t soncore_embedder_load_text(void *e,
                                   const char *model_path,
                                   const char *tokenizer_path,
                                   char *err,
                                   int32_t err_cap);

/**
 * Embeds a prompt into the CLAP shared space.
 *
 * Returns 0 on success, -1 on error, -2 when unavailable.
 *
 * # Safety
 * `e` must be a live embedder, `text` a NUL-terminated UTF-8 string, `out`
 * must have room for `soncore_embedding_dim()` floats.
 */
int32_t soncore_embed_text(void *e,
                           const char *text,
                           float *out,
                           int32_t out_cap,
                           char *err,
                           int32_t err_cap);

/**
 * Returns a static version string ("0.1.0"). Do not free.
 */
const char *soncore_dsp_version(void);

#endif  /* SONCORE_DSP_H */
