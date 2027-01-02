//go:build linux || windows

#include "vulkan_gpu.h"
#include "vulkan_shaders.h"

#include <cstddef>
#include <cstdint>
#include <cstring>
#include <new>
#include <vector>

#if defined(_WIN32)
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#define VK_CALL __stdcall
#else
#include <dlfcn.h>
#define VK_CALL
#endif

// --- Minimal self-contained Vulkan 1.0 C ABI declarations ---
// Avoids a compile-time dependency on vulkan-headers across Linux distros and
// Windows MSYS2 while remaining 100% ABI-identical to Khronos vulkan_core.h.

namespace {

typedef uint32_t VkFlags;
typedef uint32_t VkBool32;
typedef uint64_t VkDeviceSize;
typedef int32_t  VkResult;

struct VkInstance_T;
struct VkPhysicalDevice_T;
struct VkDevice_T;
struct VkQueue_T;
struct VkCommandBuffer_T;

typedef VkInstance_T*       VkInstance;
typedef VkPhysicalDevice_T* VkPhysicalDevice;
typedef VkDevice_T*         VkDevice;
typedef VkQueue_T*          VkQueue;
typedef VkCommandBuffer_T*  VkCommandBuffer;

typedef uint64_t VkDeviceMemory;
typedef uint64_t VkBuffer;
typedef uint64_t VkImage;
typedef uint64_t VkImageView;
typedef uint64_t VkShaderModule;
typedef uint64_t VkPipelineLayout;
typedef uint64_t VkPipeline;
typedef uint64_t VkRenderPass;
typedef uint64_t VkFramebuffer;
typedef uint64_t VkDescriptorSetLayout;
typedef uint64_t VkDescriptorPool;
typedef uint64_t VkDescriptorSet;
typedef uint64_t VkCommandPool;
typedef uint64_t VkFence;
typedef uint64_t VkPipelineCache;
typedef uint64_t VkSemaphore;

static constexpr uint64_t VK_NULL_H = 0;
static constexpr VkResult VK_SUCCESS = 0;
static constexpr uint32_t VK_MAKE_VER(uint32_t maj, uint32_t min, uint32_t pat) {
    return (maj << 22) | (min << 12) | pat;
}

static constexpr uint32_t VK_STYPE_APPLICATION_INFO                  = 0;
static constexpr uint32_t VK_STYPE_INSTANCE_CREATE_INFO              = 1;
static constexpr uint32_t VK_STYPE_DEVICE_QUEUE_CREATE_INFO          = 2;
static constexpr uint32_t VK_STYPE_DEVICE_CREATE_INFO                = 3;
static constexpr uint32_t VK_STYPE_SUBMIT_INFO                       = 4;
static constexpr uint32_t VK_STYPE_MEMORY_ALLOCATE_INFO              = 5;
static constexpr uint32_t VK_STYPE_FENCE_CREATE_INFO                 = 8;
static constexpr uint32_t VK_STYPE_BUFFER_CREATE_INFO                = 12;
static constexpr uint32_t VK_STYPE_IMAGE_CREATE_INFO                 = 14;
static constexpr uint32_t VK_STYPE_IMAGE_VIEW_CREATE_INFO            = 15;
static constexpr uint32_t VK_STYPE_SHADER_MODULE_CREATE_INFO         = 16;
static constexpr uint32_t VK_STYPE_PIPELINE_SHADER_STAGE_CREATE_INFO = 18;
static constexpr uint32_t VK_STYPE_PIPELINE_VERTEX_INPUT_STATE       = 19;
static constexpr uint32_t VK_STYPE_PIPELINE_INPUT_ASSEMBLY_STATE     = 20;
static constexpr uint32_t VK_STYPE_PIPELINE_VIEWPORT_STATE           = 22;
static constexpr uint32_t VK_STYPE_PIPELINE_RASTERIZATION_STATE      = 23;
static constexpr uint32_t VK_STYPE_PIPELINE_MULTISAMPLE_STATE        = 24;
static constexpr uint32_t VK_STYPE_PIPELINE_COLOR_BLEND_STATE        = 26;
static constexpr uint32_t VK_STYPE_PIPELINE_DYNAMIC_STATE            = 27;
static constexpr uint32_t VK_STYPE_GRAPHICS_PIPELINE_CREATE_INFO     = 28;
static constexpr uint32_t VK_STYPE_PIPELINE_LAYOUT_CREATE_INFO       = 30;
static constexpr uint32_t VK_STYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO = 32;
static constexpr uint32_t VK_STYPE_DESCRIPTOR_POOL_CREATE_INFO       = 33;
static constexpr uint32_t VK_STYPE_DESCRIPTOR_SET_ALLOCATE_INFO      = 34;
static constexpr uint32_t VK_STYPE_WRITE_DESCRIPTOR_SET              = 35;
static constexpr uint32_t VK_STYPE_FRAMEBUFFER_CREATE_INFO           = 37;
static constexpr uint32_t VK_STYPE_RENDER_PASS_CREATE_INFO           = 38;
static constexpr uint32_t VK_STYPE_COMMAND_POOL_CREATE_INFO          = 39;
static constexpr uint32_t VK_STYPE_COMMAND_BUFFER_ALLOCATE_INFO      = 40;
static constexpr uint32_t VK_STYPE_COMMAND_BUFFER_BEGIN_INFO         = 42;
static constexpr uint32_t VK_STYPE_RENDER_PASS_BEGIN_INFO            = 43;

static constexpr uint32_t VK_FORMAT_B8G8R8A8_UNORM = 44;

static constexpr uint32_t VK_PHYS_DEV_TYPE_INTEGRATED_GPU = 1;
static constexpr uint32_t VK_PHYS_DEV_TYPE_DISCRETE_GPU   = 2;
static constexpr uint32_t VK_PHYS_DEV_TYPE_VIRTUAL_GPU    = 3;
static constexpr uint32_t VK_PHYS_DEV_TYPE_CPU            = 4;

static constexpr VkFlags VK_QUEUE_GRAPHICS_BIT = 0x00000001u;

static constexpr VkFlags VK_MEM_PROP_DEVICE_LOCAL_BIT  = 0x00000001u;
static constexpr VkFlags VK_MEM_PROP_HOST_VISIBLE_BIT  = 0x00000002u;
static constexpr VkFlags VK_MEM_PROP_HOST_COHERENT_BIT = 0x00000004u;
static constexpr VkFlags VK_MEM_PROP_HOST_CACHED_BIT   = 0x00000008u;

static constexpr uint32_t VK_IMAGE_TYPE_2D             = 1;
static constexpr uint32_t VK_IMAGE_VIEW_TYPE_2D        = 1;
static constexpr uint32_t VK_IMAGE_TILING_OPTIMAL      = 0;
static constexpr VkFlags  VK_IMAGE_USAGE_TRANSFER_SRC  = 0x00000001u;
static constexpr VkFlags  VK_IMAGE_USAGE_COLOR_ATTACH  = 0x00000010u;
static constexpr uint32_t VK_IMAGE_LAYOUT_UNDEFINED    = 0;
static constexpr uint32_t VK_IMAGE_LAYOUT_COLOR_ATTACH = 2;
static constexpr uint32_t VK_IMAGE_LAYOUT_TRANSFER_SRC = 6;
static constexpr VkFlags  VK_IMAGE_ASPECT_COLOR_BIT    = 0x00000001u;

static constexpr VkFlags VK_BUFFER_USAGE_TRANSFER_DST   = 0x00000002u;
static constexpr VkFlags VK_BUFFER_USAGE_UNIFORM_BUFFER = 0x00000010u;

static constexpr uint32_t VK_SHARING_MODE_EXCLUSIVE = 0;
static constexpr uint32_t VK_SAMPLE_COUNT_1_BIT     = 1;

static constexpr uint32_t VK_DESC_TYPE_UNIFORM_BUFFER = 6;
static constexpr VkFlags  VK_SHADER_STAGE_VERTEX      = 0x00000001u;
static constexpr VkFlags  VK_SHADER_STAGE_FRAGMENT    = 0x00000010u;

static constexpr uint32_t VK_TOPOLOGY_TRIANGLE_LIST = 3;
static constexpr uint32_t VK_POLYGON_MODE_FILL      = 0;
static constexpr VkFlags  VK_CULL_MODE_NONE         = 0;
static constexpr uint32_t VK_FRONT_FACE_CCW         = 0;

static constexpr uint32_t VK_LOAD_OP_DONT_CARE  = 2;
static constexpr uint32_t VK_STORE_OP_STORE     = 0;
static constexpr uint32_t VK_STORE_OP_DONT_CARE = 1;

static constexpr uint32_t VK_PIPELINE_BIND_POINT_GRAPHICS = 0;
static constexpr uint32_t VK_DYNAMIC_STATE_VIEWPORT       = 0;
static constexpr uint32_t VK_DYNAMIC_STATE_SCISSOR        = 1;

static constexpr VkFlags  VK_CMD_POOL_CREATE_RESET_CB_BIT = 0x00000002u;
static constexpr uint32_t VK_CMD_BUF_LEVEL_PRIMARY        = 0;
static constexpr VkFlags  VK_CMD_BUF_USAGE_ONE_TIME_BIT   = 0x00000001u;
static constexpr uint32_t VK_SUBPASS_CONTENTS_INLINE      = 0;

static constexpr uint32_t VK_SUBPASS_EXTERNAL                  = ~0u;
static constexpr VkFlags  VK_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT = 0x00000400u;
static constexpr VkFlags  VK_STAGE_TRANSFER_BIT                = 0x00001000u;
static constexpr VkFlags  VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT = 0x00000100u;
static constexpr VkFlags  VK_ACCESS_TRANSFER_READ_BIT          = 0x00000800u;
static constexpr VkFlags  VK_COLOR_COMPONENT_RGBA              = 0x0000000Fu;

struct VkOffset2D { int32_t x, y; };
struct VkOffset3D { int32_t x, y, z; };
struct VkExtent2D { uint32_t width, height; };
struct VkExtent3D { uint32_t width, height, depth; };
struct VkRect2D   { VkOffset2D offset; VkExtent2D extent; };
struct VkViewport { float x, y, width, height, minDepth, maxDepth; };

struct VkApplicationInfo {
    uint32_t sType;
    const void* pNext;
    const char* pApplicationName;
    uint32_t applicationVersion;
    const char* pEngineName;
    uint32_t engineVersion;
    uint32_t apiVersion;
};

struct VkInstanceCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    const VkApplicationInfo* pApplicationInfo;
    uint32_t enabledLayerCount;
    const char* const* ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char* const* ppEnabledExtensionNames;
};

struct VkPhysicalDeviceProperties {
    uint32_t apiVersion;
    uint32_t driverVersion;
    uint32_t vendorID;
    uint32_t deviceID;
    uint32_t deviceType;
    char deviceName[256];
    uint8_t pipelineCacheUUID[16];
    uint8_t _limitsAndSparsePad[2048];
};

struct VkQueueFamilyProperties {
    VkFlags queueFlags;
    uint32_t queueCount;
    uint32_t timestampValidBits;
    VkExtent3D minImageTransferGranularity;
};

struct VkMemoryType {
    VkFlags propertyFlags;
    uint32_t heapIndex;
};

struct VkMemoryHeap {
    VkDeviceSize size;
    VkFlags flags;
};

struct VkPhysicalDeviceMemoryProperties {
    uint32_t memoryTypeCount;
    VkMemoryType memoryTypes[32];
    uint32_t memoryHeapCount;
    VkMemoryHeap memoryHeaps[16];
};

struct VkDeviceQueueCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t queueFamilyIndex;
    uint32_t queueCount;
    const float* pQueuePriorities;
};

struct VkDeviceCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t queueCreateInfoCount;
    const VkDeviceQueueCreateInfo* pQueueCreateInfos;
    uint32_t enabledLayerCount;
    const char* const* ppEnabledLayerNames;
    uint32_t enabledExtensionCount;
    const char* const* ppEnabledExtensionNames;
    const void* pEnabledFeatures;
};

struct VkMemoryRequirements {
    VkDeviceSize size;
    VkDeviceSize alignment;
    uint32_t memoryTypeBits;
};

struct VkMemoryAllocateInfo {
    uint32_t sType;
    const void* pNext;
    VkDeviceSize allocationSize;
    uint32_t memoryTypeIndex;
};

struct VkBufferCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkDeviceSize size;
    VkFlags usage;
    uint32_t sharingMode;
    uint32_t queueFamilyIndexCount;
    const uint32_t* pQueueFamilyIndices;
};

struct VkImageCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t imageType;
    uint32_t format;
    VkExtent3D extent;
    uint32_t mipLevels;
    uint32_t arrayLayers;
    uint32_t samples;
    uint32_t tiling;
    VkFlags usage;
    uint32_t sharingMode;
    uint32_t queueFamilyIndexCount;
    const uint32_t* pQueueFamilyIndices;
    uint32_t initialLayout;
};

struct VkComponentMapping {
    uint32_t r, g, b, a;
};

struct VkImageSubresourceRange {
    VkFlags aspectMask;
    uint32_t baseMipLevel;
    uint32_t levelCount;
    uint32_t baseArrayLayer;
    uint32_t layerCount;
};

struct VkImageViewCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkImage image;
    uint32_t viewType;
    uint32_t format;
    VkComponentMapping components;
    VkImageSubresourceRange subresourceRange;
};

struct VkShaderModuleCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    size_t codeSize;
    const uint32_t* pCode;
};

struct VkDescriptorSetLayoutBinding {
    uint32_t binding;
    uint32_t descriptorType;
    uint32_t descriptorCount;
    VkFlags stageFlags;
    const uint64_t* pImmutableSamplers;
};

struct VkDescriptorSetLayoutCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t bindingCount;
    const VkDescriptorSetLayoutBinding* pBindings;
};

struct VkDescriptorPoolSize {
    uint32_t type;
    uint32_t descriptorCount;
};

struct VkDescriptorPoolCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t maxSets;
    uint32_t poolSizeCount;
    const VkDescriptorPoolSize* pPoolSizes;
};

struct VkDescriptorSetAllocateInfo {
    uint32_t sType;
    const void* pNext;
    VkDescriptorPool descriptorPool;
    uint32_t descriptorSetCount;
    const VkDescriptorSetLayout* pSetLayouts;
};

struct VkDescriptorBufferInfo {
    VkBuffer buffer;
    VkDeviceSize offset;
    VkDeviceSize range;
};

struct VkWriteDescriptorSet {
    uint32_t sType;
    const void* pNext;
    VkDescriptorSet dstSet;
    uint32_t dstBinding;
    uint32_t dstArrayElement;
    uint32_t descriptorCount;
    uint32_t descriptorType;
    const void* pImageInfo;
    const VkDescriptorBufferInfo* pBufferInfo;
    const uint64_t* pTexelBufferView;
};

struct VkPipelineLayoutCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t setLayoutCount;
    const VkDescriptorSetLayout* pSetLayouts;
    uint32_t pushConstantRangeCount;
    const void* pPushConstantRanges;
};

struct VkAttachmentDescription {
    VkFlags flags;
    uint32_t format;
    uint32_t samples;
    uint32_t loadOp;
    uint32_t storeOp;
    uint32_t stencilLoadOp;
    uint32_t stencilStoreOp;
    uint32_t initialLayout;
    uint32_t finalLayout;
};

struct VkAttachmentReference {
    uint32_t attachment;
    uint32_t layout;
};

struct VkSubpassDescription {
    VkFlags flags;
    uint32_t pipelineBindPoint;
    uint32_t inputAttachmentCount;
    const VkAttachmentReference* pInputAttachments;
    uint32_t colorAttachmentCount;
    const VkAttachmentReference* pColorAttachments;
    const VkAttachmentReference* pResolveAttachments;
    const VkAttachmentReference* pDepthStencilAttachment;
    uint32_t preserveAttachmentCount;
    const uint32_t* pPreserveAttachments;
};

struct VkSubpassDependency {
    uint32_t srcSubpass;
    uint32_t dstSubpass;
    VkFlags srcStageMask;
    VkFlags dstStageMask;
    VkFlags srcAccessMask;
    VkFlags dstAccessMask;
    VkFlags dependencyFlags;
};

struct VkRenderPassCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t attachmentCount;
    const VkAttachmentDescription* pAttachments;
    uint32_t subpassCount;
    const VkSubpassDescription* pSubpasses;
    uint32_t dependencyCount;
    const VkSubpassDependency* pDependencies;
};

struct VkPipelineShaderStageCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkFlags stage;
    VkShaderModule module;
    const char* pName;
    const void* pSpecializationInfo;
};

struct VkPipelineVertexInputStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t vertexBindingDescriptionCount;
    const void* pVertexBindingDescriptions;
    uint32_t vertexAttributeDescriptionCount;
    const void* pVertexAttributeDescriptions;
};

struct VkPipelineInputAssemblyStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t topology;
    VkBool32 primitiveRestartEnable;
};

struct VkPipelineViewportStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t viewportCount;
    const VkViewport* pViewports;
    uint32_t scissorCount;
    const VkRect2D* pScissors;
};

struct VkPipelineRasterizationStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkBool32 depthClampEnable;
    VkBool32 rasterizerDiscardEnable;
    uint32_t polygonMode;
    VkFlags cullMode;
    uint32_t frontFace;
    VkBool32 depthBiasEnable;
    float depthBiasConstantFactor;
    float depthBiasClamp;
    float depthBiasSlopeFactor;
    float lineWidth;
};

struct VkPipelineMultisampleStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t rasterizationSamples;
    VkBool32 sampleShadingEnable;
    float minSampleShading;
    const uint32_t* pSampleMask;
    VkBool32 alphaToCoverageEnable;
    VkBool32 alphaToOneEnable;
};

struct VkPipelineColorBlendAttachmentState {
    VkBool32 blendEnable;
    uint32_t srcColorBlendFactor;
    uint32_t dstColorBlendFactor;
    uint32_t colorBlendOp;
    uint32_t srcAlphaBlendFactor;
    uint32_t dstAlphaBlendFactor;
    uint32_t alphaBlendOp;
    VkFlags colorWriteMask;
};

struct VkPipelineColorBlendStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkBool32 logicOpEnable;
    uint32_t logicOp;
    uint32_t attachmentCount;
    const VkPipelineColorBlendAttachmentState* pAttachments;
    float blendConstants[4];
};

struct VkPipelineDynamicStateCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t dynamicStateCount;
    const uint32_t* pDynamicStates;
};

struct VkGraphicsPipelineCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t stageCount;
    const VkPipelineShaderStageCreateInfo* pStages;
    const VkPipelineVertexInputStateCreateInfo* pVertexInputState;
    const VkPipelineInputAssemblyStateCreateInfo* pInputAssemblyState;
    const void* pTessellationState;
    const VkPipelineViewportStateCreateInfo* pViewportState;
    const VkPipelineRasterizationStateCreateInfo* pRasterizationState;
    const VkPipelineMultisampleStateCreateInfo* pMultisampleState;
    const void* pDepthStencilState;
    const VkPipelineColorBlendStateCreateInfo* pColorBlendState;
    const VkPipelineDynamicStateCreateInfo* pDynamicState;
    VkPipelineLayout layout;
    VkRenderPass renderPass;
    uint32_t subpass;
    VkPipeline basePipelineHandle;
    int32_t basePipelineIndex;
};

struct VkFramebufferCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    VkRenderPass renderPass;
    uint32_t attachmentCount;
    const VkImageView* pAttachments;
    uint32_t width;
    uint32_t height;
    uint32_t layers;
};

struct VkCommandPoolCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    uint32_t queueFamilyIndex;
};

struct VkCommandBufferAllocateInfo {
    uint32_t sType;
    const void* pNext;
    VkCommandPool commandPool;
    uint32_t level;
    uint32_t commandBufferCount;
};

struct VkCommandBufferBeginInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
    const void* pInheritanceInfo;
};

struct VkRenderPassBeginInfo {
    uint32_t sType;
    const void* pNext;
    VkRenderPass renderPass;
    VkFramebuffer framebuffer;
    VkRect2D renderArea;
    uint32_t clearValueCount;
    const void* pClearValues;
};

struct VkImageSubresourceLayers {
    VkFlags aspectMask;
    uint32_t mipLevel;
    uint32_t baseArrayLayer;
    uint32_t layerCount;
};

struct VkBufferImageCopy {
    VkDeviceSize bufferOffset;
    uint32_t bufferRowLength;
    uint32_t bufferImageHeight;
    VkImageSubresourceLayers imageSubresource;
    VkOffset3D imageOffset;
    VkExtent3D imageExtent;
};

struct VkSubmitInfo {
    uint32_t sType;
    const void* pNext;
    uint32_t waitSemaphoreCount;
    const VkSemaphore* pWaitSemaphores;
    const VkFlags* pWaitDstStageMask;
    uint32_t commandBufferCount;
    const VkCommandBuffer* pCommandBuffers;
    uint32_t signalSemaphoreCount;
    const VkSemaphore* pSignalSemaphores;
};

struct VkFenceCreateInfo {
    uint32_t sType;
    const void* pNext;
    VkFlags flags;
};

typedef void (VK_CALL* PFN_vkVoidFunction)(void);
typedef PFN_vkVoidFunction (VK_CALL* PFN_vkGetInstanceProcAddr)(VkInstance, const char*);
typedef PFN_vkVoidFunction (VK_CALL* PFN_vkGetDeviceProcAddr)(VkDevice, const char*);

typedef VkResult (VK_CALL* PFN_vkCreateInstance)(const VkInstanceCreateInfo*, const void*, VkInstance*);
typedef void     (VK_CALL* PFN_vkDestroyInstance)(VkInstance, const void*);
typedef VkResult (VK_CALL* PFN_vkEnumeratePhysicalDevices)(VkInstance, uint32_t*, VkPhysicalDevice*);
typedef void     (VK_CALL* PFN_vkGetPhysicalDeviceProperties)(VkPhysicalDevice, VkPhysicalDeviceProperties*);
typedef void     (VK_CALL* PFN_vkGetPhysicalDeviceQueueFamilyProperties)(VkPhysicalDevice, uint32_t*, VkQueueFamilyProperties*);
typedef void     (VK_CALL* PFN_vkGetPhysicalDeviceMemoryProperties)(VkPhysicalDevice, VkPhysicalDeviceMemoryProperties*);
typedef VkResult (VK_CALL* PFN_vkCreateDevice)(VkPhysicalDevice, const VkDeviceCreateInfo*, const void*, VkDevice*);

typedef void     (VK_CALL* PFN_vkDestroyDevice)(VkDevice, const void*);
typedef VkResult (VK_CALL* PFN_vkDeviceWaitIdle)(VkDevice);
typedef void     (VK_CALL* PFN_vkGetDeviceQueue)(VkDevice, uint32_t, uint32_t, VkQueue*);
typedef VkResult (VK_CALL* PFN_vkCreateBuffer)(VkDevice, const VkBufferCreateInfo*, const void*, VkBuffer*);
typedef void     (VK_CALL* PFN_vkDestroyBuffer)(VkDevice, VkBuffer, const void*);
typedef void     (VK_CALL* PFN_vkGetBufferMemoryRequirements)(VkDevice, VkBuffer, VkMemoryRequirements*);
typedef VkResult (VK_CALL* PFN_vkBindBufferMemory)(VkDevice, VkBuffer, VkDeviceMemory, VkDeviceSize);
typedef VkResult (VK_CALL* PFN_vkCreateImage)(VkDevice, const VkImageCreateInfo*, const void*, VkImage*);
typedef void     (VK_CALL* PFN_vkDestroyImage)(VkDevice, VkImage, const void*);
typedef void     (VK_CALL* PFN_vkGetImageMemoryRequirements)(VkDevice, VkImage, VkMemoryRequirements*);
typedef VkResult (VK_CALL* PFN_vkBindImageMemory)(VkDevice, VkImage, VkDeviceMemory, VkDeviceSize);
typedef VkResult (VK_CALL* PFN_vkAllocateMemory)(VkDevice, const VkMemoryAllocateInfo*, const void*, VkDeviceMemory*);
typedef void     (VK_CALL* PFN_vkFreeMemory)(VkDevice, VkDeviceMemory, const void*);
typedef VkResult (VK_CALL* PFN_vkMapMemory)(VkDevice, VkDeviceMemory, VkDeviceSize, VkDeviceSize, VkFlags, void**);
typedef void     (VK_CALL* PFN_vkUnmapMemory)(VkDevice, VkDeviceMemory);
typedef VkResult (VK_CALL* PFN_vkCreateImageView)(VkDevice, const VkImageViewCreateInfo*, const void*, VkImageView*);
typedef void     (VK_CALL* PFN_vkDestroyImageView)(VkDevice, VkImageView, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateShaderModule)(VkDevice, const VkShaderModuleCreateInfo*, const void*, VkShaderModule*);
typedef void     (VK_CALL* PFN_vkDestroyShaderModule)(VkDevice, VkShaderModule, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateDescriptorSetLayout)(VkDevice, const VkDescriptorSetLayoutCreateInfo*, const void*, VkDescriptorSetLayout*);
typedef void     (VK_CALL* PFN_vkDestroyDescriptorSetLayout)(VkDevice, VkDescriptorSetLayout, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateDescriptorPool)(VkDevice, const VkDescriptorPoolCreateInfo*, const void*, VkDescriptorPool*);
typedef void     (VK_CALL* PFN_vkDestroyDescriptorPool)(VkDevice, VkDescriptorPool, const void*);
typedef VkResult (VK_CALL* PFN_vkAllocateDescriptorSets)(VkDevice, const VkDescriptorSetAllocateInfo*, VkDescriptorSet*);
typedef void     (VK_CALL* PFN_vkUpdateDescriptorSets)(VkDevice, uint32_t, const VkWriteDescriptorSet*, uint32_t, const void*);
typedef VkResult (VK_CALL* PFN_vkCreatePipelineLayout)(VkDevice, const VkPipelineLayoutCreateInfo*, const void*, VkPipelineLayout*);
typedef void     (VK_CALL* PFN_vkDestroyPipelineLayout)(VkDevice, VkPipelineLayout, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateRenderPass)(VkDevice, const VkRenderPassCreateInfo*, const void*, VkRenderPass*);
typedef void     (VK_CALL* PFN_vkDestroyRenderPass)(VkDevice, VkRenderPass, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateGraphicsPipelines)(VkDevice, VkPipelineCache, uint32_t, const VkGraphicsPipelineCreateInfo*, const void*, VkPipeline*);
typedef void     (VK_CALL* PFN_vkDestroyPipeline)(VkDevice, VkPipeline, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateFramebuffer)(VkDevice, const VkFramebufferCreateInfo*, const void*, VkFramebuffer*);
typedef void     (VK_CALL* PFN_vkDestroyFramebuffer)(VkDevice, VkFramebuffer, const void*);
typedef VkResult (VK_CALL* PFN_vkCreateCommandPool)(VkDevice, const VkCommandPoolCreateInfo*, const void*, VkCommandPool*);
typedef void     (VK_CALL* PFN_vkDestroyCommandPool)(VkDevice, VkCommandPool, const void*);
typedef VkResult (VK_CALL* PFN_vkAllocateCommandBuffers)(VkDevice, const VkCommandBufferAllocateInfo*, VkCommandBuffer*);
typedef VkResult (VK_CALL* PFN_vkResetCommandBuffer)(VkCommandBuffer, VkFlags);
typedef VkResult (VK_CALL* PFN_vkBeginCommandBuffer)(VkCommandBuffer, const VkCommandBufferBeginInfo*);
typedef VkResult (VK_CALL* PFN_vkEndCommandBuffer)(VkCommandBuffer);
typedef void     (VK_CALL* PFN_vkCmdBeginRenderPass)(VkCommandBuffer, const VkRenderPassBeginInfo*, uint32_t);
typedef void     (VK_CALL* PFN_vkCmdEndRenderPass)(VkCommandBuffer);
typedef void     (VK_CALL* PFN_vkCmdBindPipeline)(VkCommandBuffer, uint32_t, VkPipeline);
typedef void     (VK_CALL* PFN_vkCmdBindDescriptorSets)(VkCommandBuffer, uint32_t, VkPipelineLayout, uint32_t, uint32_t, const VkDescriptorSet*, uint32_t, const uint32_t*);
typedef void     (VK_CALL* PFN_vkCmdSetViewport)(VkCommandBuffer, uint32_t, uint32_t, const VkViewport*);
typedef void     (VK_CALL* PFN_vkCmdSetScissor)(VkCommandBuffer, uint32_t, uint32_t, const VkRect2D*);
typedef void     (VK_CALL* PFN_vkCmdDraw)(VkCommandBuffer, uint32_t, uint32_t, uint32_t, uint32_t);
typedef void     (VK_CALL* PFN_vkCmdCopyImageToBuffer)(VkCommandBuffer, VkImage, uint32_t, VkBuffer, uint32_t, const VkBufferImageCopy*);
typedef VkResult (VK_CALL* PFN_vkQueueSubmit)(VkQueue, uint32_t, const VkSubmitInfo*, VkFence);
typedef VkResult (VK_CALL* PFN_vkCreateFence)(VkDevice, const VkFenceCreateInfo*, const void*, VkFence*);
typedef void     (VK_CALL* PFN_vkDestroyFence)(VkDevice, VkFence, const void*);
typedef VkResult (VK_CALL* PFN_vkWaitForFences)(VkDevice, uint32_t, const VkFence*, VkBool32, uint64_t);
typedef VkResult (VK_CALL* PFN_vkResetFences)(VkDevice, uint32_t, const VkFence*);

} // namespace

struct VizVulkan {
#if defined(_WIN32)
    HMODULE lib = nullptr;
#else
    void* lib = nullptr;
#endif
    PFN_vkGetInstanceProcAddr pfnGetInstanceProcAddr = nullptr;
    PFN_vkGetDeviceProcAddr   pfnGetDeviceProcAddr   = nullptr;

    PFN_vkDestroyInstance                      vkDestroyInstance = nullptr;
    PFN_vkEnumeratePhysicalDevices             vkEnumeratePhysicalDevices = nullptr;
    PFN_vkGetPhysicalDeviceProperties          vkGetPhysicalDeviceProperties = nullptr;
    PFN_vkGetPhysicalDeviceQueueFamilyProperties vkGetPhysicalDeviceQueueFamilyProperties = nullptr;
    PFN_vkGetPhysicalDeviceMemoryProperties    vkGetPhysicalDeviceMemoryProperties = nullptr;
    PFN_vkCreateDevice                         vkCreateDevice = nullptr;

    PFN_vkDestroyDevice             vkDestroyDevice = nullptr;
    PFN_vkDeviceWaitIdle            vkDeviceWaitIdle = nullptr;
    PFN_vkGetDeviceQueue            vkGetDeviceQueue = nullptr;
    PFN_vkCreateBuffer              vkCreateBuffer = nullptr;
    PFN_vkDestroyBuffer             vkDestroyBuffer = nullptr;
    PFN_vkGetBufferMemoryRequirements vkGetBufferMemoryRequirements = nullptr;
    PFN_vkBindBufferMemory          vkBindBufferMemory = nullptr;
    PFN_vkCreateImage               vkCreateImage = nullptr;
    PFN_vkDestroyImage              vkDestroyImage = nullptr;
    PFN_vkGetImageMemoryRequirements vkGetImageMemoryRequirements = nullptr;
    PFN_vkBindImageMemory           vkBindImageMemory = nullptr;
    PFN_vkAllocateMemory            vkAllocateMemory = nullptr;
    PFN_vkFreeMemory                vkFreeMemory = nullptr;
    PFN_vkMapMemory                 vkMapMemory = nullptr;
    PFN_vkUnmapMemory               vkUnmapMemory = nullptr;
    PFN_vkCreateImageView           vkCreateImageView = nullptr;
    PFN_vkDestroyImageView          vkDestroyImageView = nullptr;
    PFN_vkCreateShaderModule        vkCreateShaderModule = nullptr;
    PFN_vkDestroyShaderModule       vkDestroyShaderModule = nullptr;
    PFN_vkCreateDescriptorSetLayout vkCreateDescriptorSetLayout = nullptr;
    PFN_vkDestroyDescriptorSetLayout vkDestroyDescriptorSetLayout = nullptr;
    PFN_vkCreateDescriptorPool      vkCreateDescriptorPool = nullptr;
    PFN_vkDestroyDescriptorPool     vkDestroyDescriptorPool = nullptr;
    PFN_vkAllocateDescriptorSets    vkAllocateDescriptorSets = nullptr;
    PFN_vkUpdateDescriptorSets      vkUpdateDescriptorSets = nullptr;
    PFN_vkCreatePipelineLayout      vkCreatePipelineLayout = nullptr;
    PFN_vkDestroyPipelineLayout     vkDestroyPipelineLayout = nullptr;
    PFN_vkCreateRenderPass          vkCreateRenderPass = nullptr;
    PFN_vkDestroyRenderPass         vkDestroyRenderPass = nullptr;
    PFN_vkCreateGraphicsPipelines   vkCreateGraphicsPipelines = nullptr;
    PFN_vkDestroyPipeline           vkDestroyPipeline = nullptr;
    PFN_vkCreateFramebuffer         vkCreateFramebuffer = nullptr;
    PFN_vkDestroyFramebuffer        vkDestroyFramebuffer = nullptr;
    PFN_vkCreateCommandPool         vkCreateCommandPool = nullptr;
    PFN_vkDestroyCommandPool        vkDestroyCommandPool = nullptr;
    PFN_vkAllocateCommandBuffers    vkAllocateCommandBuffers = nullptr;
    PFN_vkResetCommandBuffer        vkResetCommandBuffer = nullptr;
    PFN_vkBeginCommandBuffer        vkBeginCommandBuffer = nullptr;
    PFN_vkEndCommandBuffer          vkEndCommandBuffer = nullptr;
    PFN_vkCmdBeginRenderPass        vkCmdBeginRenderPass = nullptr;
    PFN_vkCmdEndRenderPass          vkCmdEndRenderPass = nullptr;
    PFN_vkCmdBindPipeline           vkCmdBindPipeline = nullptr;
    PFN_vkCmdBindDescriptorSets     vkCmdBindDescriptorSets = nullptr;
    PFN_vkCmdSetViewport            vkCmdSetViewport = nullptr;
    PFN_vkCmdSetScissor             vkCmdSetScissor = nullptr;
    PFN_vkCmdDraw                   vkCmdDraw = nullptr;
    PFN_vkCmdCopyImageToBuffer      vkCmdCopyImageToBuffer = nullptr;
    PFN_vkQueueSubmit               vkQueueSubmit = nullptr;
    PFN_vkCreateFence               vkCreateFence = nullptr;
    PFN_vkDestroyFence              vkDestroyFence = nullptr;
    PFN_vkWaitForFences             vkWaitForFences = nullptr;
    PFN_vkResetFences               vkResetFences = nullptr;

    VkInstance instance = nullptr;
    VkPhysicalDevice physDev = nullptr;
    VkPhysicalDeviceMemoryProperties memProps = {};
    uint32_t queueFamily = 0;

    VkDevice device = nullptr;
    VkQueue queue = nullptr;

    VkRenderPass renderPass = VK_NULL_H;
    VkDescriptorSetLayout descSetLayout = VK_NULL_H;
    VkPipelineLayout pipelineLayout = VK_NULL_H;
    VkPipeline pipeline = VK_NULL_H;
    VkDescriptorPool descPool = VK_NULL_H;
    VkDescriptorSet descSet = VK_NULL_H;

    VkBuffer uboBuf = VK_NULL_H;
    VkDeviceMemory uboMem = VK_NULL_H;
    void* uboMapped = nullptr;

    VkCommandPool cmdPool = VK_NULL_H;
    VkCommandBuffer cmdBuf = nullptr;
    VkFence fence = VK_NULL_H;

    // Size-dependent offscreen color target and readback staging buffer.
    VkImage colorImg = VK_NULL_H;
    VkDeviceMemory colorMem = VK_NULL_H;
    VkImageView colorView = VK_NULL_H;
    VkFramebuffer framebuffer = VK_NULL_H;
    VkBuffer readbackBuf = VK_NULL_H;
    VkDeviceMemory readbackMem = VK_NULL_H;
    void* readbackMapped = nullptr;
    int width = 0;
    int height = 0;
};

static int findMemoryType(const VkPhysicalDeviceMemoryProperties& props, uint32_t typeBits, VkFlags req) {
    for (uint32_t i = 0; i < props.memoryTypeCount && i < 32; ++i) {
        if ((typeBits & (1u << i)) && (props.memoryTypes[i].propertyFlags & req) == req) {
            return static_cast<int>(i);
        }
    }
    return -1;
}

static int deviceTypeScore(uint32_t deviceType) {
    switch (deviceType) {
    case VK_PHYS_DEV_TYPE_DISCRETE_GPU:   return 400;
    case VK_PHYS_DEV_TYPE_INTEGRATED_GPU: return 300;
    case VK_PHYS_DEV_TYPE_VIRTUAL_GPU:    return 200;
    case VK_PHYS_DEV_TYPE_CPU:            return -1; // Skip CPU software Vulkan so hardware OpenGL can win.
    default:                              return 100;
    }
}

static void releaseTargets(VizVulkan* v) {
    if (!v || !v->device) return;
    if (v->readbackMapped && v->readbackMem && v->vkUnmapMemory) {
        v->vkUnmapMemory(v->device, v->readbackMem);
        v->readbackMapped = nullptr;
    }
    if (v->readbackBuf && v->vkDestroyBuffer) {
        v->vkDestroyBuffer(v->device, v->readbackBuf, nullptr);
        v->readbackBuf = VK_NULL_H;
    }
    if (v->readbackMem && v->vkFreeMemory) {
        v->vkFreeMemory(v->device, v->readbackMem, nullptr);
        v->readbackMem = VK_NULL_H;
    }
    if (v->framebuffer && v->vkDestroyFramebuffer) {
        v->vkDestroyFramebuffer(v->device, v->framebuffer, nullptr);
        v->framebuffer = VK_NULL_H;
    }
    if (v->colorView && v->vkDestroyImageView) {
        v->vkDestroyImageView(v->device, v->colorView, nullptr);
        v->colorView = VK_NULL_H;
    }
    if (v->colorImg && v->vkDestroyImage) {
        v->vkDestroyImage(v->device, v->colorImg, nullptr);
        v->colorImg = VK_NULL_H;
    }
    if (v->colorMem && v->vkFreeMemory) {
        v->vkFreeMemory(v->device, v->colorMem, nullptr);
        v->colorMem = VK_NULL_H;
    }
    v->width = 0;
    v->height = 0;
}

static bool ensureTargets(VizVulkan* v, int width, int height) {
    if (v->framebuffer && v->colorImg && v->readbackBuf && v->readbackMapped &&
        v->width == width && v->height == height) {
        return true;
    }
    if (v->vkDeviceWaitIdle) {
        v->vkDeviceWaitIdle(v->device);
    }
    releaseTargets(v);

    VkImageCreateInfo ici = {};
    ici.sType = VK_STYPE_IMAGE_CREATE_INFO;
    ici.imageType = VK_IMAGE_TYPE_2D;
    ici.format = VK_FORMAT_B8G8R8A8_UNORM;
    ici.extent = { static_cast<uint32_t>(width), static_cast<uint32_t>(height), 1 };
    ici.mipLevels = 1;
    ici.arrayLayers = 1;
    ici.samples = VK_SAMPLE_COUNT_1_BIT;
    ici.tiling = VK_IMAGE_TILING_OPTIMAL;
    ici.usage = VK_IMAGE_USAGE_COLOR_ATTACH | VK_IMAGE_USAGE_TRANSFER_SRC;
    ici.sharingMode = VK_SHARING_MODE_EXCLUSIVE;
    ici.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;

    if (v->vkCreateImage(v->device, &ici, nullptr, &v->colorImg) != VK_SUCCESS) {
        releaseTargets(v);
        return false;
    }

    VkMemoryRequirements imgReq = {};
    v->vkGetImageMemoryRequirements(v->device, v->colorImg, &imgReq);
    int imgMemIdx = findMemoryType(v->memProps, imgReq.memoryTypeBits, VK_MEM_PROP_DEVICE_LOCAL_BIT);
    if (imgMemIdx < 0) {
        imgMemIdx = findMemoryType(v->memProps, imgReq.memoryTypeBits, 0);
    }
    if (imgMemIdx < 0) {
        releaseTargets(v);
        return false;
    }

    VkMemoryAllocateInfo imgAlloc = {};
    imgAlloc.sType = VK_STYPE_MEMORY_ALLOCATE_INFO;
    imgAlloc.allocationSize = imgReq.size;
    imgAlloc.memoryTypeIndex = static_cast<uint32_t>(imgMemIdx);
    if (v->vkAllocateMemory(v->device, &imgAlloc, nullptr, &v->colorMem) != VK_SUCCESS ||
        v->vkBindImageMemory(v->device, v->colorImg, v->colorMem, 0) != VK_SUCCESS) {
        releaseTargets(v);
        return false;
    }

    VkImageViewCreateInfo vci = {};
    vci.sType = VK_STYPE_IMAGE_VIEW_CREATE_INFO;
    vci.image = v->colorImg;
    vci.viewType = VK_IMAGE_VIEW_TYPE_2D;
    vci.format = VK_FORMAT_B8G8R8A8_UNORM;
    vci.subresourceRange = { VK_IMAGE_ASPECT_COLOR_BIT, 0, 1, 0, 1 };
    if (v->vkCreateImageView(v->device, &vci, nullptr, &v->colorView) != VK_SUCCESS) {
        releaseTargets(v);
        return false;
    }

    VkFramebufferCreateInfo fbci = {};
    fbci.sType = VK_STYPE_FRAMEBUFFER_CREATE_INFO;
    fbci.renderPass = v->renderPass;
    fbci.attachmentCount = 1;
    fbci.pAttachments = &v->colorView;
    fbci.width = static_cast<uint32_t>(width);
    fbci.height = static_cast<uint32_t>(height);
    fbci.layers = 1;
    if (v->vkCreateFramebuffer(v->device, &fbci, nullptr, &v->framebuffer) != VK_SUCCESS) {
        releaseTargets(v);
        return false;
    }

    VkDeviceSize bufSize = static_cast<VkDeviceSize>(width) * static_cast<VkDeviceSize>(height) * 4u;
    VkBufferCreateInfo bci = {};
    bci.sType = VK_STYPE_BUFFER_CREATE_INFO;
    bci.size = bufSize;
    bci.usage = VK_BUFFER_USAGE_TRANSFER_DST;
    bci.sharingMode = VK_SHARING_MODE_EXCLUSIVE;
    if (v->vkCreateBuffer(v->device, &bci, nullptr, &v->readbackBuf) != VK_SUCCESS) {
        releaseTargets(v);
        return false;
    }

    VkMemoryRequirements bufReq = {};
    v->vkGetBufferMemoryRequirements(v->device, v->readbackBuf, &bufReq);
    // Prefer host-cached coherent memory for fast CPU memcpy readback.
    int rbMemIdx = findMemoryType(v->memProps, bufReq.memoryTypeBits,
                                  VK_MEM_PROP_HOST_VISIBLE_BIT | VK_MEM_PROP_HOST_COHERENT_BIT | VK_MEM_PROP_HOST_CACHED_BIT);
    if (rbMemIdx < 0) {
        rbMemIdx = findMemoryType(v->memProps, bufReq.memoryTypeBits,
                                  VK_MEM_PROP_HOST_VISIBLE_BIT | VK_MEM_PROP_HOST_COHERENT_BIT);
    }
    if (rbMemIdx < 0) {
        releaseTargets(v);
        return false;
    }

    VkMemoryAllocateInfo rbAlloc = {};
    rbAlloc.sType = VK_STYPE_MEMORY_ALLOCATE_INFO;
    rbAlloc.allocationSize = bufReq.size;
    rbAlloc.memoryTypeIndex = static_cast<uint32_t>(rbMemIdx);
    if (v->vkAllocateMemory(v->device, &rbAlloc, nullptr, &v->readbackMem) != VK_SUCCESS ||
        v->vkBindBufferMemory(v->device, v->readbackBuf, v->readbackMem, 0) != VK_SUCCESS ||
        v->vkMapMemory(v->device, v->readbackMem, 0, bufSize, 0, &v->readbackMapped) != VK_SUCCESS ||
        !v->readbackMapped) {
        releaseTargets(v);
        return false;
    }

    v->width = width;
    v->height = height;
    return true;
}

template <typename T>
static bool loadInstFn(VizVulkan* v, const char* name, T& out) {
    out = reinterpret_cast<T>(v->pfnGetInstanceProcAddr(v->instance, name));
    return out != nullptr;
}

template <typename T>
static bool loadDevFn(VizVulkan* v, const char* name, T& out) {
    out = reinterpret_cast<T>(v->pfnGetDeviceProcAddr(v->device, name));
    return out != nullptr;
}

extern "C" {

VizVulkan* viz_vk_create(char* deviceNameOut, int deviceNameCap) {
    VizVulkan* v = new (std::nothrow) VizVulkan();
    if (!v) return nullptr;

#if defined(_WIN32)
    v->lib = LoadLibraryExW(L"vulkan-1.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!v->lib) {
        viz_vk_destroy(v);
        return nullptr;
    }
    v->pfnGetInstanceProcAddr = reinterpret_cast<PFN_vkGetInstanceProcAddr>(
        reinterpret_cast<void*>(GetProcAddress(v->lib, "vkGetInstanceProcAddr")));
#else
    v->lib = dlopen("libvulkan.so.1", RTLD_LAZY | RTLD_LOCAL);
    if (!v->lib) {
        v->lib = dlopen("libvulkan.so", RTLD_LAZY | RTLD_LOCAL);
    }
    if (!v->lib) {
        viz_vk_destroy(v);
        return nullptr;
    }
    v->pfnGetInstanceProcAddr = reinterpret_cast<PFN_vkGetInstanceProcAddr>(
        dlsym(v->lib, "vkGetInstanceProcAddr"));
#endif
    if (!v->pfnGetInstanceProcAddr) {
        viz_vk_destroy(v);
        return nullptr;
    }

    auto fnCreateInstance = reinterpret_cast<PFN_vkCreateInstance>(
        v->pfnGetInstanceProcAddr(nullptr, "vkCreateInstance"));
    if (!fnCreateInstance) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkApplicationInfo appInfo = {};
    appInfo.sType = VK_STYPE_APPLICATION_INFO;
    appInfo.pApplicationName = "Tenebraefy";
    appInfo.applicationVersion = VK_MAKE_VER(0, 2, 11);
    appInfo.pEngineName = "TenebraefyViz";
    appInfo.engineVersion = VK_MAKE_VER(1, 0, 0);
    appInfo.apiVersion = VK_MAKE_VER(1, 0, 0);

    VkInstanceCreateInfo instCI = {};
    instCI.sType = VK_STYPE_INSTANCE_CREATE_INFO;
    instCI.pApplicationInfo = &appInfo;

    if (fnCreateInstance(&instCI, nullptr, &v->instance) != VK_SUCCESS || !v->instance) {
        viz_vk_destroy(v);
        return nullptr;
    }

    if (!loadInstFn(v, "vkDestroyInstance", v->vkDestroyInstance) ||
        !loadInstFn(v, "vkEnumeratePhysicalDevices", v->vkEnumeratePhysicalDevices) ||
        !loadInstFn(v, "vkGetPhysicalDeviceProperties", v->vkGetPhysicalDeviceProperties) ||
        !loadInstFn(v, "vkGetPhysicalDeviceQueueFamilyProperties", v->vkGetPhysicalDeviceQueueFamilyProperties) ||
        !loadInstFn(v, "vkGetPhysicalDeviceMemoryProperties", v->vkGetPhysicalDeviceMemoryProperties) ||
        !loadInstFn(v, "vkCreateDevice", v->vkCreateDevice) ||
        !loadInstFn(v, "vkGetDeviceProcAddr", v->pfnGetDeviceProcAddr)) {
        viz_vk_destroy(v);
        return nullptr;
    }

    uint32_t devCount = 0;
    if (v->vkEnumeratePhysicalDevices(v->instance, &devCount, nullptr) != VK_SUCCESS || devCount == 0) {
        viz_vk_destroy(v);
        return nullptr;
    }
    std::vector<VkPhysicalDevice> devs(devCount);
    if (v->vkEnumeratePhysicalDevices(v->instance, &devCount, devs.data()) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    int bestScore = -1;
    uint32_t bestQueueFamily = 0;
    VkPhysicalDeviceProperties bestProps = {};

    for (VkPhysicalDevice cand : devs) {
        VkPhysicalDeviceProperties props = {};
        v->vkGetPhysicalDeviceProperties(cand, &props);
        int score = deviceTypeScore(props.deviceType);
        if (score < 0) continue;

        uint32_t qCount = 0;
        v->vkGetPhysicalDeviceQueueFamilyProperties(cand, &qCount, nullptr);
        if (qCount == 0) continue;
        std::vector<VkQueueFamilyProperties> qProps(qCount);
        v->vkGetPhysicalDeviceQueueFamilyProperties(cand, &qCount, qProps.data());

        int gfxFamily = -1;
        for (uint32_t qi = 0; qi < qCount; ++qi) {
            if ((qProps[qi].queueFlags & VK_QUEUE_GRAPHICS_BIT) && qProps[qi].queueCount > 0) {
                gfxFamily = static_cast<int>(qi);
                break;
            }
        }
        if (gfxFamily < 0) continue;

        if (score > bestScore) {
            bestScore = score;
            v->physDev = cand;
            bestQueueFamily = static_cast<uint32_t>(gfxFamily);
            bestProps = props;
        }
    }

    if (!v->physDev) {
        viz_vk_destroy(v);
        return nullptr;
    }

    v->queueFamily = bestQueueFamily;
    v->vkGetPhysicalDeviceMemoryProperties(v->physDev, &v->memProps);

    float qPrio = 1.0f;
    VkDeviceQueueCreateInfo qci = {};
    qci.sType = VK_STYPE_DEVICE_QUEUE_CREATE_INFO;
    qci.queueFamilyIndex = v->queueFamily;
    qci.queueCount = 1;
    qci.pQueuePriorities = &qPrio;

    VkDeviceCreateInfo dci = {};
    dci.sType = VK_STYPE_DEVICE_CREATE_INFO;
    dci.queueCreateInfoCount = 1;
    dci.pQueueCreateInfos = &qci;

    if (v->vkCreateDevice(v->physDev, &dci, nullptr, &v->device) != VK_SUCCESS || !v->device) {
        viz_vk_destroy(v);
        return nullptr;
    }

    if (!loadDevFn(v, "vkDestroyDevice", v->vkDestroyDevice) ||
        !loadDevFn(v, "vkDeviceWaitIdle", v->vkDeviceWaitIdle) ||
        !loadDevFn(v, "vkGetDeviceQueue", v->vkGetDeviceQueue) ||
        !loadDevFn(v, "vkCreateBuffer", v->vkCreateBuffer) ||
        !loadDevFn(v, "vkDestroyBuffer", v->vkDestroyBuffer) ||
        !loadDevFn(v, "vkGetBufferMemoryRequirements", v->vkGetBufferMemoryRequirements) ||
        !loadDevFn(v, "vkBindBufferMemory", v->vkBindBufferMemory) ||
        !loadDevFn(v, "vkCreateImage", v->vkCreateImage) ||
        !loadDevFn(v, "vkDestroyImage", v->vkDestroyImage) ||
        !loadDevFn(v, "vkGetImageMemoryRequirements", v->vkGetImageMemoryRequirements) ||
        !loadDevFn(v, "vkBindImageMemory", v->vkBindImageMemory) ||
        !loadDevFn(v, "vkAllocateMemory", v->vkAllocateMemory) ||
        !loadDevFn(v, "vkFreeMemory", v->vkFreeMemory) ||
        !loadDevFn(v, "vkMapMemory", v->vkMapMemory) ||
        !loadDevFn(v, "vkUnmapMemory", v->vkUnmapMemory) ||
        !loadDevFn(v, "vkCreateImageView", v->vkCreateImageView) ||
        !loadDevFn(v, "vkDestroyImageView", v->vkDestroyImageView) ||
        !loadDevFn(v, "vkCreateShaderModule", v->vkCreateShaderModule) ||
        !loadDevFn(v, "vkDestroyShaderModule", v->vkDestroyShaderModule) ||
        !loadDevFn(v, "vkCreateDescriptorSetLayout", v->vkCreateDescriptorSetLayout) ||
        !loadDevFn(v, "vkDestroyDescriptorSetLayout", v->vkDestroyDescriptorSetLayout) ||
        !loadDevFn(v, "vkCreateDescriptorPool", v->vkCreateDescriptorPool) ||
        !loadDevFn(v, "vkDestroyDescriptorPool", v->vkDestroyDescriptorPool) ||
        !loadDevFn(v, "vkAllocateDescriptorSets", v->vkAllocateDescriptorSets) ||
        !loadDevFn(v, "vkUpdateDescriptorSets", v->vkUpdateDescriptorSets) ||
        !loadDevFn(v, "vkCreatePipelineLayout", v->vkCreatePipelineLayout) ||
        !loadDevFn(v, "vkDestroyPipelineLayout", v->vkDestroyPipelineLayout) ||
        !loadDevFn(v, "vkCreateRenderPass", v->vkCreateRenderPass) ||
        !loadDevFn(v, "vkDestroyRenderPass", v->vkDestroyRenderPass) ||
        !loadDevFn(v, "vkCreateGraphicsPipelines", v->vkCreateGraphicsPipelines) ||
        !loadDevFn(v, "vkDestroyPipeline", v->vkDestroyPipeline) ||
        !loadDevFn(v, "vkCreateFramebuffer", v->vkCreateFramebuffer) ||
        !loadDevFn(v, "vkDestroyFramebuffer", v->vkDestroyFramebuffer) ||
        !loadDevFn(v, "vkCreateCommandPool", v->vkCreateCommandPool) ||
        !loadDevFn(v, "vkDestroyCommandPool", v->vkDestroyCommandPool) ||
        !loadDevFn(v, "vkAllocateCommandBuffers", v->vkAllocateCommandBuffers) ||
        !loadDevFn(v, "vkResetCommandBuffer", v->vkResetCommandBuffer) ||
        !loadDevFn(v, "vkBeginCommandBuffer", v->vkBeginCommandBuffer) ||
        !loadDevFn(v, "vkEndCommandBuffer", v->vkEndCommandBuffer) ||
        !loadDevFn(v, "vkCmdBeginRenderPass", v->vkCmdBeginRenderPass) ||
        !loadDevFn(v, "vkCmdEndRenderPass", v->vkCmdEndRenderPass) ||
        !loadDevFn(v, "vkCmdBindPipeline", v->vkCmdBindPipeline) ||
        !loadDevFn(v, "vkCmdBindDescriptorSets", v->vkCmdBindDescriptorSets) ||
        !loadDevFn(v, "vkCmdSetViewport", v->vkCmdSetViewport) ||
        !loadDevFn(v, "vkCmdSetScissor", v->vkCmdSetScissor) ||
        !loadDevFn(v, "vkCmdDraw", v->vkCmdDraw) ||
        !loadDevFn(v, "vkCmdCopyImageToBuffer", v->vkCmdCopyImageToBuffer) ||
        !loadDevFn(v, "vkQueueSubmit", v->vkQueueSubmit) ||
        !loadDevFn(v, "vkCreateFence", v->vkCreateFence) ||
        !loadDevFn(v, "vkDestroyFence", v->vkDestroyFence) ||
        !loadDevFn(v, "vkWaitForFences", v->vkWaitForFences) ||
        !loadDevFn(v, "vkResetFences", v->vkResetFences)) {
        viz_vk_destroy(v);
        return nullptr;
    }

    v->vkGetDeviceQueue(v->device, v->queueFamily, 0, &v->queue);
    if (!v->queue) {
        viz_vk_destroy(v);
        return nullptr;
    }

    // Create persistently mapped uniform buffer.
    VkBufferCreateInfo ubci = {};
    ubci.sType = VK_STYPE_BUFFER_CREATE_INFO;
    ubci.size = sizeof(VizVulkanFrameData);
    ubci.usage = VK_BUFFER_USAGE_UNIFORM_BUFFER;
    ubci.sharingMode = VK_SHARING_MODE_EXCLUSIVE;
    if (v->vkCreateBuffer(v->device, &ubci, nullptr, &v->uboBuf) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkMemoryRequirements uboReq = {};
    v->vkGetBufferMemoryRequirements(v->device, v->uboBuf, &uboReq);
    int uboMemIdx = findMemoryType(v->memProps, uboReq.memoryTypeBits,
                                   VK_MEM_PROP_HOST_VISIBLE_BIT | VK_MEM_PROP_HOST_COHERENT_BIT);
    if (uboMemIdx < 0) {
        viz_vk_destroy(v);
        return nullptr;
    }
    VkMemoryAllocateInfo uboAlloc = {};
    uboAlloc.sType = VK_STYPE_MEMORY_ALLOCATE_INFO;
    uboAlloc.allocationSize = uboReq.size;
    uboAlloc.memoryTypeIndex = static_cast<uint32_t>(uboMemIdx);
    if (v->vkAllocateMemory(v->device, &uboAlloc, nullptr, &v->uboMem) != VK_SUCCESS ||
        v->vkBindBufferMemory(v->device, v->uboBuf, v->uboMem, 0) != VK_SUCCESS ||
        v->vkMapMemory(v->device, v->uboMem, 0, sizeof(VizVulkanFrameData), 0, &v->uboMapped) != VK_SUCCESS ||
        !v->uboMapped) {
        viz_vk_destroy(v);
        return nullptr;
    }

    // Render pass: color attachment transitions directly to TRANSFER_SRC_OPTIMAL on end.
    VkAttachmentDescription colorAtt = {};
    colorAtt.format = VK_FORMAT_B8G8R8A8_UNORM;
    colorAtt.samples = VK_SAMPLE_COUNT_1_BIT;
    colorAtt.loadOp = VK_LOAD_OP_DONT_CARE;
    colorAtt.storeOp = VK_STORE_OP_STORE;
    colorAtt.stencilLoadOp = VK_LOAD_OP_DONT_CARE;
    colorAtt.stencilStoreOp = VK_STORE_OP_DONT_CARE;
    colorAtt.initialLayout = VK_IMAGE_LAYOUT_UNDEFINED;
    colorAtt.finalLayout = VK_IMAGE_LAYOUT_TRANSFER_SRC;

    VkAttachmentReference colorRef = {};
    colorRef.attachment = 0;
    colorRef.layout = VK_IMAGE_LAYOUT_COLOR_ATTACH;

    VkSubpassDescription subpass = {};
    subpass.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS;
    subpass.colorAttachmentCount = 1;
    subpass.pColorAttachments = &colorRef;

    VkSubpassDependency dep = {};
    dep.srcSubpass = 0;
    dep.dstSubpass = VK_SUBPASS_EXTERNAL;
    dep.srcStageMask = VK_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT;
    dep.dstStageMask = VK_STAGE_TRANSFER_BIT;
    dep.srcAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT;
    dep.dstAccessMask = VK_ACCESS_TRANSFER_READ_BIT;

    VkRenderPassCreateInfo rpci = {};
    rpci.sType = VK_STYPE_RENDER_PASS_CREATE_INFO;
    rpci.attachmentCount = 1;
    rpci.pAttachments = &colorAtt;
    rpci.subpassCount = 1;
    rpci.pSubpasses = &subpass;
    rpci.dependencyCount = 1;
    rpci.pDependencies = &dep;
    if (v->vkCreateRenderPass(v->device, &rpci, nullptr, &v->renderPass) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    // Descriptor set layout, pool, and set (binding 0 = UBO in fragment stage).
    VkDescriptorSetLayoutBinding uboBinding = {};
    uboBinding.binding = 0;
    uboBinding.descriptorType = VK_DESC_TYPE_UNIFORM_BUFFER;
    uboBinding.descriptorCount = 1;
    uboBinding.stageFlags = VK_SHADER_STAGE_FRAGMENT;

    VkDescriptorSetLayoutCreateInfo dslci = {};
    dslci.sType = VK_STYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO;
    dslci.bindingCount = 1;
    dslci.pBindings = &uboBinding;
    if (v->vkCreateDescriptorSetLayout(v->device, &dslci, nullptr, &v->descSetLayout) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkDescriptorPoolSize poolSize = { VK_DESC_TYPE_UNIFORM_BUFFER, 1 };
    VkDescriptorPoolCreateInfo dpci = {};
    dpci.sType = VK_STYPE_DESCRIPTOR_POOL_CREATE_INFO;
    dpci.maxSets = 1;
    dpci.poolSizeCount = 1;
    dpci.pPoolSizes = &poolSize;
    if (v->vkCreateDescriptorPool(v->device, &dpci, nullptr, &v->descPool) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkDescriptorSetAllocateInfo dsai = {};
    dsai.sType = VK_STYPE_DESCRIPTOR_SET_ALLOCATE_INFO;
    dsai.descriptorPool = v->descPool;
    dsai.descriptorSetCount = 1;
    dsai.pSetLayouts = &v->descSetLayout;
    if (v->vkAllocateDescriptorSets(v->device, &dsai, &v->descSet) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkDescriptorBufferInfo dbi = { v->uboBuf, 0, sizeof(VizVulkanFrameData) };
    VkWriteDescriptorSet wds = {};
    wds.sType = VK_STYPE_WRITE_DESCRIPTOR_SET;
    wds.dstSet = v->descSet;
    wds.dstBinding = 0;
    wds.descriptorCount = 1;
    wds.descriptorType = VK_DESC_TYPE_UNIFORM_BUFFER;
    wds.pBufferInfo = &dbi;
    v->vkUpdateDescriptorSets(v->device, 1, &wds, 0, nullptr);

    VkPipelineLayoutCreateInfo plci = {};
    plci.sType = VK_STYPE_PIPELINE_LAYOUT_CREATE_INFO;
    plci.setLayoutCount = 1;
    plci.pSetLayouts = &v->descSetLayout;
    if (v->vkCreatePipelineLayout(v->device, &plci, nullptr, &v->pipelineLayout) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    // Create SPIR-V shader modules.
    VkShaderModule vertMod = VK_NULL_H;
    VkShaderModule fragMod = VK_NULL_H;
    VkShaderModuleCreateInfo smci = {};
    smci.sType = VK_STYPE_SHADER_MODULE_CREATE_INFO;
    smci.codeSize = sizeof(kVizVertSPV);
    smci.pCode = kVizVertSPV;
    if (v->vkCreateShaderModule(v->device, &smci, nullptr, &vertMod) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }
    smci.codeSize = sizeof(kVizFragSPV);
    smci.pCode = kVizFragSPV;
    if (v->vkCreateShaderModule(v->device, &smci, nullptr, &fragMod) != VK_SUCCESS) {
        v->vkDestroyShaderModule(v->device, vertMod, nullptr);
        viz_vk_destroy(v);
        return nullptr;
    }

    VkPipelineShaderStageCreateInfo stages[2] = {};
    stages[0].sType = VK_STYPE_PIPELINE_SHADER_STAGE_CREATE_INFO;
    stages[0].stage = VK_SHADER_STAGE_VERTEX;
    stages[0].module = vertMod;
    stages[0].pName = "main";
    stages[1].sType = VK_STYPE_PIPELINE_SHADER_STAGE_CREATE_INFO;
    stages[1].stage = VK_SHADER_STAGE_FRAGMENT;
    stages[1].module = fragMod;
    stages[1].pName = "main";

    VkPipelineVertexInputStateCreateInfo vis = {};
    vis.sType = VK_STYPE_PIPELINE_VERTEX_INPUT_STATE;

    VkPipelineInputAssemblyStateCreateInfo ias = {};
    ias.sType = VK_STYPE_PIPELINE_INPUT_ASSEMBLY_STATE;
    ias.topology = VK_TOPOLOGY_TRIANGLE_LIST;

    VkPipelineViewportStateCreateInfo vps = {};
    vps.sType = VK_STYPE_PIPELINE_VIEWPORT_STATE;
    vps.viewportCount = 1;
    vps.scissorCount = 1;

    VkPipelineRasterizationStateCreateInfo rs = {};
    rs.sType = VK_STYPE_PIPELINE_RASTERIZATION_STATE;
    rs.polygonMode = VK_POLYGON_MODE_FILL;
    rs.cullMode = VK_CULL_MODE_NONE;
    rs.frontFace = VK_FRONT_FACE_CCW;
    rs.lineWidth = 1.0f;

    VkPipelineMultisampleStateCreateInfo ms = {};
    ms.sType = VK_STYPE_PIPELINE_MULTISAMPLE_STATE;
    ms.rasterizationSamples = VK_SAMPLE_COUNT_1_BIT;

    VkPipelineColorBlendAttachmentState cba = {};
    cba.colorWriteMask = VK_COLOR_COMPONENT_RGBA;

    VkPipelineColorBlendStateCreateInfo cbs = {};
    cbs.sType = VK_STYPE_PIPELINE_COLOR_BLEND_STATE;
    cbs.attachmentCount = 1;
    cbs.pAttachments = &cba;

    uint32_t dynStates[2] = { VK_DYNAMIC_STATE_VIEWPORT, VK_DYNAMIC_STATE_SCISSOR };
    VkPipelineDynamicStateCreateInfo ds = {};
    ds.sType = VK_STYPE_PIPELINE_DYNAMIC_STATE;
    ds.dynamicStateCount = 2;
    ds.pDynamicStates = dynStates;

    VkGraphicsPipelineCreateInfo gpci = {};
    gpci.sType = VK_STYPE_GRAPHICS_PIPELINE_CREATE_INFO;
    gpci.stageCount = 2;
    gpci.pStages = stages;
    gpci.pVertexInputState = &vis;
    gpci.pInputAssemblyState = &ias;
    gpci.pViewportState = &vps;
    gpci.pRasterizationState = &rs;
    gpci.pMultisampleState = &ms;
    gpci.pColorBlendState = &cbs;
    gpci.pDynamicState = &ds;
    gpci.layout = v->pipelineLayout;
    gpci.renderPass = v->renderPass;
    gpci.subpass = 0;

    VkResult pipeRes = v->vkCreateGraphicsPipelines(v->device, VK_NULL_H, 1, &gpci, nullptr, &v->pipeline);
    v->vkDestroyShaderModule(v->device, fragMod, nullptr);
    v->vkDestroyShaderModule(v->device, vertMod, nullptr);
    if (pipeRes != VK_SUCCESS || !v->pipeline) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkCommandPoolCreateInfo cpci = {};
    cpci.sType = VK_STYPE_COMMAND_POOL_CREATE_INFO;
    cpci.flags = VK_CMD_POOL_CREATE_RESET_CB_BIT;
    cpci.queueFamilyIndex = v->queueFamily;
    if (v->vkCreateCommandPool(v->device, &cpci, nullptr, &v->cmdPool) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkCommandBufferAllocateInfo cbai = {};
    cbai.sType = VK_STYPE_COMMAND_BUFFER_ALLOCATE_INFO;
    cbai.commandPool = v->cmdPool;
    cbai.level = VK_CMD_BUF_LEVEL_PRIMARY;
    cbai.commandBufferCount = 1;
    if (v->vkAllocateCommandBuffers(v->device, &cbai, &v->cmdBuf) != VK_SUCCESS || !v->cmdBuf) {
        viz_vk_destroy(v);
        return nullptr;
    }

    VkFenceCreateInfo fci = {};
    fci.sType = VK_STYPE_FENCE_CREATE_INFO;
    if (v->vkCreateFence(v->device, &fci, nullptr, &v->fence) != VK_SUCCESS) {
        viz_vk_destroy(v);
        return nullptr;
    }

    if (deviceNameOut && deviceNameCap > 0) {
        std::strncpy(deviceNameOut, bestProps.deviceName, static_cast<size_t>(deviceNameCap - 1));
        deviceNameOut[deviceNameCap - 1] = '\0';
    }

    return v;
}

int viz_vk_render_bgra(VizVulkan* v, const VizVulkanFrameData* data,
                       int width, int height, uint8_t* outBGRA, int outStride) {
    if (!v || !v->device || !v->uboMapped || !data || !outBGRA ||
        width < 16 || height < 16 || width > 8192 || height > 8192 || outStride < width * 4) {
        return 0;
    }
    if (!ensureTargets(v, width, height)) {
        return 0;
    }

    std::memcpy(v->uboMapped, data, sizeof(VizVulkanFrameData));

    if (v->vkResetFences(v->device, 1, &v->fence) != VK_SUCCESS ||
        v->vkResetCommandBuffer(v->cmdBuf, 0) != VK_SUCCESS) {
        return 0;
    }

    VkCommandBufferBeginInfo bi = {};
    bi.sType = VK_STYPE_COMMAND_BUFFER_BEGIN_INFO;
    bi.flags = VK_CMD_BUF_USAGE_ONE_TIME_BIT;
    if (v->vkBeginCommandBuffer(v->cmdBuf, &bi) != VK_SUCCESS) {
        return 0;
    }

    VkRenderPassBeginInfo rpbi = {};
    rpbi.sType = VK_STYPE_RENDER_PASS_BEGIN_INFO;
    rpbi.renderPass = v->renderPass;
    rpbi.framebuffer = v->framebuffer;
    rpbi.renderArea = { { 0, 0 }, { static_cast<uint32_t>(width), static_cast<uint32_t>(height) } };
    v->vkCmdBeginRenderPass(v->cmdBuf, &rpbi, VK_SUBPASS_CONTENTS_INLINE);

    v->vkCmdBindPipeline(v->cmdBuf, VK_PIPELINE_BIND_POINT_GRAPHICS, v->pipeline);
    v->vkCmdBindDescriptorSets(v->cmdBuf, VK_PIPELINE_BIND_POINT_GRAPHICS, v->pipelineLayout,
                               0, 1, &v->descSet, 0, nullptr);

    VkViewport vp = { 0.0f, 0.0f, static_cast<float>(width), static_cast<float>(height), 0.0f, 1.0f };
    VkRect2D sc = { { 0, 0 }, { static_cast<uint32_t>(width), static_cast<uint32_t>(height) } };
    v->vkCmdSetViewport(v->cmdBuf, 0, 1, &vp);
    v->vkCmdSetScissor(v->cmdBuf, 0, 1, &sc);
    v->vkCmdDraw(v->cmdBuf, 3, 1, 0, 0);

    v->vkCmdEndRenderPass(v->cmdBuf);

    VkBufferImageCopy region = {};
    region.imageSubresource = { VK_IMAGE_ASPECT_COLOR_BIT, 0, 0, 1 };
    region.imageExtent = { static_cast<uint32_t>(width), static_cast<uint32_t>(height), 1 };
    v->vkCmdCopyImageToBuffer(v->cmdBuf, v->colorImg, VK_IMAGE_LAYOUT_TRANSFER_SRC, v->readbackBuf, 1, &region);

    if (v->vkEndCommandBuffer(v->cmdBuf) != VK_SUCCESS) {
        return 0;
    }

    VkSubmitInfo si = {};
    si.sType = VK_STYPE_SUBMIT_INFO;
    si.commandBufferCount = 1;
    si.pCommandBuffers = &v->cmdBuf;
    if (v->vkQueueSubmit(v->queue, 1, &si, v->fence) != VK_SUCCESS) {
        return 0;
    }
    if (v->vkWaitForFences(v->device, 1, &v->fence, 1, 2000000000ULL) != VK_SUCCESS) {
        return 0;
    }

    const int rowBytes = width * 4;
    const uint8_t* src = static_cast<const uint8_t*>(v->readbackMapped);
    if (outStride == rowBytes) {
        std::memcpy(outBGRA, src, static_cast<size_t>(rowBytes) * static_cast<size_t>(height));
    } else {
        for (int y = 0; y < height; ++y) {
            std::memcpy(outBGRA + static_cast<size_t>(y) * static_cast<size_t>(outStride),
                        src + static_cast<size_t>(y) * static_cast<size_t>(rowBytes),
                        static_cast<size_t>(rowBytes));
        }
    }
    return 1;
}

void viz_vk_destroy(VizVulkan* v) {
    if (!v) return;
    if (v->device) {
        if (v->vkDeviceWaitIdle) v->vkDeviceWaitIdle(v->device);
        releaseTargets(v);
        if (v->fence && v->vkDestroyFence) v->vkDestroyFence(v->device, v->fence, nullptr);
        if (v->cmdPool && v->vkDestroyCommandPool) v->vkDestroyCommandPool(v->device, v->cmdPool, nullptr);
        if (v->pipeline && v->vkDestroyPipeline) v->vkDestroyPipeline(v->device, v->pipeline, nullptr);
        if (v->pipelineLayout && v->vkDestroyPipelineLayout) v->vkDestroyPipelineLayout(v->device, v->pipelineLayout, nullptr);
        if (v->descPool && v->vkDestroyDescriptorPool) v->vkDestroyDescriptorPool(v->device, v->descPool, nullptr);
        if (v->descSetLayout && v->vkDestroyDescriptorSetLayout) v->vkDestroyDescriptorSetLayout(v->device, v->descSetLayout, nullptr);
        if (v->renderPass && v->vkDestroyRenderPass) v->vkDestroyRenderPass(v->device, v->renderPass, nullptr);
        if (v->uboMapped && v->uboMem && v->vkUnmapMemory) v->vkUnmapMemory(v->device, v->uboMem);
        if (v->uboBuf && v->vkDestroyBuffer) v->vkDestroyBuffer(v->device, v->uboBuf, nullptr);
        if (v->uboMem && v->vkFreeMemory) v->vkFreeMemory(v->device, v->uboMem, nullptr);
        if (v->vkDestroyDevice) v->vkDestroyDevice(v->device, nullptr);
    }
    if (v->instance && v->vkDestroyInstance) {
        v->vkDestroyInstance(v->instance, nullptr);
    }
#if defined(_WIN32)
    if (v->lib) FreeLibrary(v->lib);
#else
    if (v->lib) dlclose(v->lib);
#endif
    delete v;
}

} // extern "C"
