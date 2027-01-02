//go:build windows

#pragma once

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VizD3D11 VizD3D11;

typedef struct VizFrameData {
    float resX;
    float resY;
    float time;
    float beat;
    float mode;
    float dark;
    float pad0;
    float pad1;
    float bars[64];
    float peaks[64];
    float wave[128];
} VizFrameData;

VizD3D11* viz_d3d11_create(char* adapterNameOut, int adapterNameCap);
int       viz_d3d11_render_bgra(VizD3D11* v, const VizFrameData* data, int width, int height, uint8_t* outBGRA, int outStride);
void      viz_d3d11_destroy(VizD3D11* v);

#ifdef __cplusplus
}
#endif
