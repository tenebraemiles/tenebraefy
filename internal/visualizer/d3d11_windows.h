#ifndef TENEBRAEFY_D3D11_H
#define TENEBRAEFY_D3D11_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VizD3D11 VizD3D11;

typedef struct {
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

VizD3D11* viz_d3d11_create(uintptr_t hwnd, int width, int height, char* adapterNameOut, int adapterNameCap);
void viz_d3d11_resize(VizD3D11* v, int width, int height);
int  viz_d3d11_render(VizD3D11* v, const VizFrameData* data);
void viz_d3d11_destroy(VizD3D11* v);

#ifdef __cplusplus
}
#endif

#endif
