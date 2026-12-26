// SPDX-License-Identifier: GPL-3.0-only
//
// Garceslab Anime, a fork of Seanime (GPL-3.0). This file is part of it.
//
// This program is free software: you can redistribute it and/or modify it under the terms of the
// GNU General Public License as published by the Free Software Foundation, version 3 of the
// License. It is distributed in the hope that it will
// be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License (LICENSE in the
// repository) for more details.
//
// blocksync: an LD_PRELOAD shim for llama-server on laptop GPUs (Garceslab Anime, subtitle
// translation; docs/features/subtitle-translation.md, "Heat: the CUDA busy-wait").
//
// By default the CUDA runtime makes the thread that waits for the GPU spin: llama-server's main
// thread sits at ~99 % of a CPU core during every request, which took the mini PC's CPU to ~92 °C
// within a minute. This sets CU_CTX_SCHED_BLOCKING_SYNC on every GPU's primary context before
// llama.cpp creates it, so waiting for the GPU sleeps instead: measured ~5 % CPU, the CPU at
// ~68–70 °C, and 1–3 % less speed. REQUIRED on laptop GPUs.
//
// Build (with the same C library as the llama-swap image, see the docs):
//   gcc -O2 -shared -fPIC -o libblocksync.so blocksync.c -ldl
// Use (llama-swap.yaml, per model):
//   env:
//     - "LD_PRELOAD=/config/libblocksync.so"
// BLOCKSYNC_FLAGS overrides the flags (4 = blocking sync, the default; 2 = yield).
// LD_PRELOAD is inherited by every child process: set it per model in llama-swap.yaml, not for the
// whole container (the shim only changes how CUDA waits, so in other programs it does nothing
// harmful).
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
typedef int (*cuInit_t)(unsigned);
typedef int (*cuCount_t)(int*);
typedef int (*cuGet_t)(int*, int);
typedef int (*cuSetFlags_t)(int, unsigned);
__attribute__((constructor)) static void blocksync_init(void) {
    const char *f = getenv("BLOCKSYNC_FLAGS"); unsigned flags = f ? (unsigned)atoi(f) : 4; // 4 = BLOCKING_SYNC, 2 = YIELD
    void *h = dlopen("libcuda.so.1", RTLD_NOW | RTLD_GLOBAL);
    if (!h) { fprintf(stderr, "blocksync: no libcuda\n"); return; }
    cuInit_t ci = (cuInit_t)dlsym(h, "cuInit");
    cuCount_t cc = (cuCount_t)dlsym(h, "cuDeviceGetCount");
    cuGet_t cg = (cuGet_t)dlsym(h, "cuDeviceGet");
    cuSetFlags_t sf = (cuSetFlags_t)dlsym(h, "cuDevicePrimaryCtxSetFlags_v2");
    if (!sf) sf = (cuSetFlags_t)dlsym(h, "cuDevicePrimaryCtxSetFlags");
    if (!ci || !cc || !cg || !sf) { fprintf(stderr, "blocksync: missing syms\n"); return; }
    int r = ci(0), n = 0; cc(&n);
    for (int i = 0; i < n; i++) {
        int d = 0;
        int g = cg(&d, i);
        if (g != 0) { fprintf(stderr, "blocksync: init=%d dev%d not found -> %d\n", r, i, g); continue; }
        int e = sf(d, flags);
        fprintf(stderr, "blocksync: init=%d dev%d flags=%u -> %d\n", r, i, flags, e);
    }
}
