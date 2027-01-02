#ifndef TENEBRAEFY_VIZ_VULKAN_GPU_H
#define TENEBRAEFY_VIZ_VULKAN_GPU_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VizVulkan VizVulkan;

// std140-aligned uniform block matching vulkan_shaders.h (1056 bytes).
typedef struct VizVulkanFrameData {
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
} VizVulkanFrameData;

// Creates an offscreen Vulkan 1.0 renderer targeting a hardware GPU (skips
// CPU-emulated Vulkan devices like lavapipe so hardware OpenGL can be preferred).
// Dynamically loads libvulkan.so.1 on Linux or vulkan-1.dll on Windows.
// Returns NULL if no hardware Vulkan GPU is available.
VizVulkan* viz_vk_create(char* deviceNameOut, int deviceNameCap);

// Renders one frame into the GPU color target and copies tightly packed BGRA8
// pixels into outBGRA (width * 4 <= outStride). Returns 1 on success, 0 on error.
int viz_vk_render_bgra(VizVulkan* v, const VizVulkanFrameData* data,
                       int width, int height, uint8_t* outBGRA, int outStride);

// Releases all Vulkan resources and unloads the Vulkan loader library.
void viz_vk_destroy(VizVulkan* v);

#ifdef __cplusplus
}
#endif

#endif // TENEBRAEFY_VIZ_VULKAN_GPU_H
