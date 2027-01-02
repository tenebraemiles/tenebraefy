#ifndef TENEBRAEFY_VIZ_D3D12_WINDOWS_H
#define TENEBRAEFY_VIZ_D3D12_WINDOWS_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VizD3D12 VizD3D12;

// 16-byte aligned constant buffer layout matching HLSL VizCB (1056 bytes;
// uploaded into a 256-byte-aligned 1280-byte D3D12 upload buffer).
typedef struct VizD3D12FrameData {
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
} VizD3D12FrameData;

// Creates an offscreen Direct3D 12 renderer targeting a hardware DXGI adapter
// (skips software/WARP adapters so hardware Vulkan/OpenGL can be preferred).
// Returns NULL if no hardware D3D12 device is available.
VizD3D12* viz_d3d12_create(char* adapterNameOut, int adapterNameCap);

// Renders one frame into the GPU BGRA8 render target and copies tightly packed
// BGRA pixels into outBGRA (width * 4 <= outStride). Returns 1 on success.
int viz_d3d12_render_bgra(VizD3D12* v, const VizD3D12FrameData* data,
                          int width, int height, uint8_t* outBGRA, int outStride);

// Releases all Direct3D 12 resources and unloads system DLLs.
void viz_d3d12_destroy(VizD3D12* v);

#ifdef __cplusplus
}
#endif

#endif // TENEBRAEFY_VIZ_D3D12_WINDOWS_H
