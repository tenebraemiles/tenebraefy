//go:build windows

#include "d3d12_windows.h"

#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <initguid.h>
#include <d3d12.h>
#include <dxgi1_4.h>
#include <d3dcompiler.h>
#include <cstring>
#include <new>

typedef HRESULT(WINAPI* PFN_CreateDXGIFactory1)(REFIID, void**);
typedef HRESULT(WINAPI* PFN_D3D12CreateDevice)(IUnknown*, D3D_FEATURE_LEVEL, REFIID, void**);
typedef HRESULT(WINAPI* PFN_D3D12SerializeRootSignature)(
    const D3D12_ROOT_SIGNATURE_DESC*, D3D_ROOT_SIGNATURE_VERSION, ID3DBlob**, ID3DBlob**);
typedef HRESULT(WINAPI* PFN_D3DCompile)(
    LPCVOID, SIZE_T, LPCSTR, const D3D_SHADER_MACRO*, ID3DInclude*,
    LPCSTR, LPCSTR, UINT, UINT, ID3DBlob**, ID3DBlob**);

// GCC MinGW-w64 and MSVC disagree on the x64 COM ABI for methods that return
// small structs by value (MSVC passes a hidden out-pointer in RDX, whereas GCC
// expects the 8-byte struct in RAX). Invoking ID3D12DescriptorHeap vtable slot
// 9 explicitly with the MSVC out-pointer signature is 100% ABI-safe on both
// GCC and MSVC.
static D3D12_CPU_DESCRIPTOR_HANDLE getHeapStartCPU(ID3D12DescriptorHeap* heap) {
    typedef void(WINAPI* PFN_GetCPUStart)(ID3D12DescriptorHeap*, D3D12_CPU_DESCRIPTOR_HANDLE*);
    void** vtbl = *reinterpret_cast<void***>(heap);
    D3D12_CPU_DESCRIPTOR_HANDLE out = { 0 };
    reinterpret_cast<PFN_GetCPUStart>(vtbl[9])(heap, &out);
    return out;
}

static const char* kHLSLSource = R"HLSL(
cbuffer VizCB : register(b0) {
    float4 uParams;     // x=resX, y=resY, z=time, w=beat
    float4 uFlags;      // x=mode, y=dark
    float4 uBars[16];   // 64 bars
    float4 uPeaks[16];  // 64 peaks
    float4 uWave[32];   // 128 waveform samples
};

struct VSOut {
    float4 pos : SV_POSITION;
    float2 uv  : TEXCOORD0;
};

VSOut VSMain(uint id : SV_VertexID) {
    VSOut o;
    // Clockwise fullscreen triangle in NDC: (-1,-1), (-1,3), (3,-1).
    float2 p = float2((id == 2) ? 3.0 : -1.0, (id == 1) ? 3.0 : -1.0);
    o.pos = float4(p, 0.0, 1.0);
    o.uv  = float2(p.x * 0.5 + 0.5, 0.5 - p.y * 0.5);
    return o;
}

float getBar(int idx) {
    idx = clamp(idx, 0, 63);
    float4 v = uBars[idx >> 2];
    int c = idx & 3;
    return (c == 0) ? v.x : ((c == 1) ? v.y : ((c == 2) ? v.z : v.w));
}

float getPeak(int idx) {
    idx = clamp(idx, 0, 63);
    float4 v = uPeaks[idx >> 2];
    int c = idx & 3;
    return (c == 0) ? v.x : ((c == 1) ? v.y : ((c == 2) ? v.z : v.w));
}

float getWave(int idx) {
    idx = clamp(idx, 0, 127);
    float4 v = uWave[idx >> 2];
    int c = idx & 3;
    return (c == 0) ? v.x : ((c == 1) ? v.y : ((c == 2) ? v.z : v.w));
}

float sampleBarSmooth(float t) {
    float f = clamp(t, 0.0, 1.0) * 63.0;
    int i0 = (int)floor(f);
    int i1 = min(i0 + 1, 63);
    return lerp(getBar(i0), getBar(i1), frac(f));
}

float sampleWaveSmooth(float t) {
    float f = clamp(t, 0.0, 1.0) * 127.0;
    int i0 = (int)floor(f);
    int i1 = min(i0 + 1, 127);
    return lerp(getWave(i0), getWave(i1), frac(f));
}

float3 spectrumColor(float t) {
    float3 c0 = float3(0.118, 0.843, 0.376);
    float3 c1 = float3(0.000, 0.831, 1.000);
    float3 c2 = float3(0.659, 0.333, 0.969);
    if (t < 0.5) return lerp(c0, c1, t * 2.0);
    return lerp(c1, c2, (t - 0.5) * 2.0);
}

float3 renderBars(float2 uv, float2 res, float time, float beat, bool dark) {
    float3 bg = dark
        ? lerp(float3(0.032, 0.038, 0.056), float3(0.058, 0.064, 0.095), 1.0 - uv.y)
        : lerp(float3(0.935, 0.945, 0.965), float3(0.975, 0.980, 0.992), 1.0 - uv.y);

    float2 center = float2(0.5, 0.72);
    float dGlow = length((uv - center) * float2(1.0, 1.6));
    float3 auraCol = lerp(float3(0.118, 0.843, 0.376), float3(0.45, 0.28, 0.92), 0.5 + 0.5 * sin(time * 0.45));
    bg += auraCol * exp(-dGlow * 2.6) * (dark ? (0.12 + beat * 0.18) : (0.04 + beat * 0.07));

    float padX = 0.035;
    float baseY = 0.74;
    float maxH  = 0.62;
    float reflH = 0.20;

    float baseDist = abs(uv.y - baseY) * res.y;
    if (uv.x >= padX && uv.x <= 1.0 - padX) {
        bg = lerp(bg, dark ? float3(0.28, 0.34, 0.44) : float3(0.70, 0.74, 0.82), (1.0 - smoothstep(0.0, 1.5, baseDist)) * 0.55);
    }
    if (uv.x < padX || uv.x > 1.0 - padX) return bg;

    float nx = (uv.x - padX) / (1.0 - 2.0 * padX);
    float fIdx = nx * 64.0;
    int idx = clamp((int)floor(fIdx), 0, 63);
    float cellX = frac(fIdx);
    float bar = getBar(idx);
    float peak = getPeak(idx);
    float t = (float)idx / 63.0;
    float3 col = spectrumColor(t);

    float margin = 0.15;
    float aaX = max(1.0 / (res.x * (1.0 - 2.0 * padX) / 64.0), 0.02);
    float maskX = smoothstep(margin - aaX, margin + aaX, cellX) *
                  smoothstep(margin - aaX, margin + aaX, 1.0 - cellX);

    float barH = max(bar * maxH, 3.0 / res.y);
    float topY = baseY - barH;
    float aaY = 1.5 / res.y;

    if (uv.y <= baseY + aaY) {
        float maskY = smoothstep(topY - aaY, topY + aaY, uv.y) *
                      (1.0 - smoothstep(baseY - aaY, baseY + aaY, uv.y));
        float verticalGrad = saturate((baseY - uv.y) / max(barH, 0.001));
        float3 barCol = lerp(col * 0.62, col * 1.18 + float3(0.08, 0.08, 0.08), verticalGrad);
        bg = lerp(bg, barCol, maskX * maskY);

        float distY = max(0.0, topY - uv.y);
        float glow = exp(-distY * 22.0) * bar * (dark ? 0.26 : 0.09);
        bg += col * glow * smoothstep(0.0, 0.5, 1.0 - abs(cellX - 0.5) * 2.0);
    }

    if (uv.y > baseY) {
        float rH = max(bar * reflH, 2.0 / res.y);
        float rBot = baseY + rH;
        float rMaskY = smoothstep(baseY, baseY + aaY * 2.0, uv.y) *
                       (1.0 - smoothstep(rBot - aaY, rBot + aaY, uv.y));
        float fade = pow(saturate(1.0 - (uv.y - baseY) / max(rH, 0.001)), 1.7);
        bg = lerp(bg, col, maskX * rMaskY * fade * (dark ? 0.32 : 0.18));
    }

    if (peak > 0.015) {
        float pkY = baseY - peak * maxH - (3.5 / res.y);
        float pkHalf = 1.6 / res.y;
        float pkMaskY = 1.0 - smoothstep(pkHalf - aaY, pkHalf + aaY, abs(uv.y - pkY));
        float3 pkCol = saturate(col + float3(0.28, 0.28, 0.28));
        bg = lerp(bg, pkCol, maskX * pkMaskY);
    }

    return bg;
}

float3 renderAurora(float2 uv, float2 res, float time, float beat, bool dark) {
    float3 bg = dark
        ? lerp(float3(0.025, 0.032, 0.055), float3(0.055, 0.048, 0.095), uv.y)
        : lerp(float3(0.94, 0.955, 0.975), float3(0.98, 0.985, 0.995), uv.y);

    float midY = 0.56;
    float specVal = sampleBarSmooth(uv.x);
    float specY = midY - specVal * 0.42;
    float3 col = spectrumColor(uv.x);

    if (uv.y >= specY && uv.y <= midY) {
        float t = saturate((midY - uv.y) / max(midY - specY, 0.001));
        bg = lerp(bg, col, (dark ? 0.42 : 0.24) * pow(t, 0.65));
    }
    float mirY = midY + specVal * 0.16;
    if (uv.y > midY && uv.y <= mirY) {
        float t = saturate(1.0 - (uv.y - midY) / max(mirY - midY, 0.001));
        bg = lerp(bg, col, t * (dark ? 0.20 : 0.10));
    }

    float dSpec = abs(uv.y - specY) * res.y;
    bg += col * exp(-dSpec * 0.35) * (dark ? 0.85 : 0.55);
    bg = lerp(bg, saturate(col + 0.25), 1.0 - smoothstep(0.4, 2.0, dSpec));

    float specVal2 = sampleBarSmooth(saturate(uv.x * 0.92 + 0.04)) * 0.72;
    float specY2 = midY - specVal2 * 0.38 - 0.02 * sin(uv.x * 10.0 + time * 2.2);
    float dSpec2 = abs(uv.y - specY2) * res.y;
    float3 col2 = spectrumColor(frac(uv.x + 0.25));
    bg += col2 * exp(-dSpec2 * 0.28) * (dark ? 0.45 : 0.25);

    float wave = sampleWaveSmooth(uv.x);
    float waveY = midY + wave * 0.28;
    float dWave = abs(uv.y - waveY) * res.y;
    float3 waveCol = dark ? float3(0.45, 0.96, 1.0) : float3(0.0, 0.44, 0.82);
    bg += waveCol * exp(-dWave * 0.42) * (dark ? (0.75 + beat * 0.35) : 0.40);
    bg = lerp(bg, waveCol, 1.0 - smoothstep(0.5, 2.2, dWave));

    return bg;
}

float3 renderEclipse(float2 uv, float2 res, float time, float beat, bool dark) {
    float3 bg = dark
        ? float3(0.028, 0.033, 0.052)
        : float3(0.945, 0.955, 0.972);

    float aspect = res.x / max(res.y, 1.0);
    float2 p = (uv - 0.5) * float2(aspect, 1.0);
    float r = length(p);
    float angle = atan2(p.y, p.x);
    float normAng = frac((angle + 1.5707963) / 6.2831853 + 1.0);

    float symT = (normAng < 0.5) ? (normAng * 2.0) : ((1.0 - normAng) * 2.0);
    int idx = clamp((int)floor(symT * 63.0), 0, 63);
    float bar = sampleBarSmooth(symT);
    float peak = getPeak(idx);

    float baseR = 0.195 + beat * 0.032;
    float maxRay = 0.235;
    float3 col = spectrumColor(symT);

    float halo = exp(-abs(r - baseR) * 14.0) * (0.35 + beat * 0.55);
    bg += col * halo * (dark ? 0.55 : 0.22);

    float raySlot = frac(normAng * 64.0);
    float rayMaskAng = smoothstep(0.16, 0.28, raySlot) * smoothstep(0.16, 0.28, 1.0 - raySlot);
    float rayStart = baseR + 0.012;
    float rayEnd = rayStart + max(bar * maxRay, 0.008);
    float aaR = 2.0 / min(res.x, res.y);
    float rayMaskR = smoothstep(rayStart - aaR, rayStart + aaR, r) *
                     (1.0 - smoothstep(rayEnd - aaR, rayEnd + aaR, r));
    float gradR = saturate((r - rayStart) / max(rayEnd - rayStart, 0.001));
    float3 rayCol = lerp(col * 0.72, saturate(col + 0.22), gradR);
    bg = lerp(bg, rayCol, rayMaskAng * rayMaskR);

    if (peak > 0.02) {
        float pkR = rayStart + peak * maxRay + 0.012;
        float pkMask = (1.0 - smoothstep(0.002, 0.0065, abs(r - pkR))) * rayMaskAng;
        bg = lerp(bg, saturate(col + 0.35), pkMask);
    }

    float discMask = 1.0 - smoothstep(baseR - aaR, baseR + aaR, r);
    float3 coreCol = dark
        ? lerp(float3(0.045, 0.068, 0.062), float3(0.022, 0.025, 0.040), saturate(r / baseR))
        : float3(0.985, 0.990, 0.995);
    bg = lerp(bg, coreCol, discMask);

    float wave = sampleWaveSmooth(normAng);
    float wR = baseR * 0.58 + wave * 0.045;
    float wDist = abs(r - wR);
    bg = lerp(bg, float3(0.118, 0.843, 0.376), (1.0 - smoothstep(0.0012, 0.005, wDist)) * discMask * 0.85);

    float ring = 1.0 - smoothstep(0.0015, 0.0065, abs(r - baseR));
    float3 rimCol = lerp(float3(0.118, 0.843, 0.376), float3(0.0, 0.831, 1.0), 0.5 + 0.5 * sin(angle * 2.0 - time * 1.4));
    bg = lerp(bg, rimCol, ring * (0.75 + beat * 0.25));

    return bg;
}

float4 PSMain(VSOut i) : SV_TARGET {
    float2 res = max(uParams.xy, float2(1.0, 1.0));
    float time = uParams.z;
    float beat = uParams.w;
    int mode   = (int)(uFlags.x + 0.5);
    bool dark  = uFlags.y > 0.5;

    float3 col;
    if (mode == 1) {
        col = renderAurora(i.uv, res, time, beat, dark);
    } else if (mode == 2) {
        col = renderEclipse(i.uv, res, time, beat, dark);
    } else {
        col = renderBars(i.uv, res, time, beat, dark);
    }
    return float4(saturate(col), 1.0);
}
)HLSL";

struct VizD3D12 {
    HMODULE hD3D12 = nullptr;
    HMODULE hDXGI = nullptr;
    HMODULE hD3DCompiler = nullptr;

    ID3D12Device* device = nullptr;
    ID3D12CommandQueue* queue = nullptr;
    ID3D12CommandAllocator* cmdAlloc = nullptr;
    ID3D12GraphicsCommandList* cmdList = nullptr;
    ID3D12Fence* fence = nullptr;
    HANDLE fenceEvent = nullptr;
    UINT64 fenceVal = 0;

    ID3D12DescriptorHeap* rtvHeap = nullptr;
    D3D12_CPU_DESCRIPTOR_HANDLE rtvHandle = { 0 };
    ID3D12RootSignature* rootSig = nullptr;
    ID3D12PipelineState* pso = nullptr;

    ID3D12Resource* cbUpload = nullptr;
    void* cbMapped = nullptr;

    ID3D12Resource* rtTex = nullptr;
    ID3D12Resource* readbackBuf = nullptr;
    void* readbackMapped = nullptr;
    UINT readbackPitch = 0;
    int width = 0;
    int height = 0;
};

static bool waitForGPU(VizD3D12* v) {
    if (!v || !v->queue || !v->fence || !v->fenceEvent) return false;
    v->fenceVal++;
    if (FAILED(v->queue->Signal(v->fence, v->fenceVal))) {
        return false;
    }
    if (v->fence->GetCompletedValue() < v->fenceVal) {
        if (FAILED(v->fence->SetEventOnCompletion(v->fenceVal, v->fenceEvent))) {
            return false;
        }
        if (WaitForSingleObject(v->fenceEvent, 2000) != WAIT_OBJECT_0) {
            return false;
        }
    }
    return true;
}

static void releaseTargets(VizD3D12* v) {
    if (!v) return;
    if (v->readbackMapped && v->readbackBuf) {
        D3D12_RANGE written = { 0, 0 };
        v->readbackBuf->Unmap(0, &written);
        v->readbackMapped = nullptr;
    }
    if (v->readbackBuf) {
        v->readbackBuf->Release();
        v->readbackBuf = nullptr;
    }
    if (v->rtTex) {
        v->rtTex->Release();
        v->rtTex = nullptr;
    }
    v->readbackPitch = 0;
    v->width = 0;
    v->height = 0;
}

static bool ensureTargets(VizD3D12* v, int width, int height) {
    if (v->rtTex && v->readbackBuf && v->readbackMapped && v->width == width && v->height == height) {
        return true;
    }
    waitForGPU(v);
    releaseTargets(v);

    D3D12_HEAP_PROPERTIES defaultHeap = {};
    defaultHeap.Type = D3D12_HEAP_TYPE_DEFAULT;

    D3D12_RESOURCE_DESC rtDesc = {};
    rtDesc.Dimension = D3D12_RESOURCE_DIMENSION_TEXTURE2D;
    rtDesc.Width = static_cast<UINT64>(width);
    rtDesc.Height = static_cast<UINT>(height);
    rtDesc.DepthOrArraySize = 1;
    rtDesc.MipLevels = 1;
    rtDesc.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
    rtDesc.SampleDesc.Count = 1;
    rtDesc.Layout = D3D12_TEXTURE_LAYOUT_UNKNOWN;
    rtDesc.Flags = D3D12_RESOURCE_FLAG_ALLOW_RENDER_TARGET;

    if (FAILED(v->device->CreateCommittedResource(
            &defaultHeap, D3D12_HEAP_FLAG_NONE, &rtDesc,
            D3D12_RESOURCE_STATE_COPY_SOURCE, nullptr,
            IID_ID3D12Resource, reinterpret_cast<void**>(&v->rtTex))) || !v->rtTex) {
        releaseTargets(v);
        return false;
    }

    v->device->CreateRenderTargetView(v->rtTex, nullptr, v->rtvHandle);

    // D3D12 requires texture copy row pitch aligned to D3D12_TEXTURE_DATA_PITCH_ALIGNMENT (256).
    UINT rowPitch = (static_cast<UINT>(width) * 4u + 255u) & ~255u;
    UINT64 totalBytes = static_cast<UINT64>(rowPitch) * static_cast<UINT64>(height);

    D3D12_HEAP_PROPERTIES rbHeap = {};
    rbHeap.Type = D3D12_HEAP_TYPE_READBACK;

    D3D12_RESOURCE_DESC rbDesc = {};
    rbDesc.Dimension = D3D12_RESOURCE_DIMENSION_BUFFER;
    rbDesc.Width = totalBytes;
    rbDesc.Height = 1;
    rbDesc.DepthOrArraySize = 1;
    rbDesc.MipLevels = 1;
    rbDesc.Format = DXGI_FORMAT_UNKNOWN;
    rbDesc.SampleDesc.Count = 1;
    rbDesc.Layout = D3D12_TEXTURE_LAYOUT_ROW_MAJOR;

    if (FAILED(v->device->CreateCommittedResource(
            &rbHeap, D3D12_HEAP_FLAG_NONE, &rbDesc,
            D3D12_RESOURCE_STATE_COPY_DEST, nullptr,
            IID_ID3D12Resource, reinterpret_cast<void**>(&v->readbackBuf))) || !v->readbackBuf) {
        releaseTargets(v);
        return false;
    }

    D3D12_RANGE readRange = { 0, static_cast<SIZE_T>(totalBytes) };
    if (FAILED(v->readbackBuf->Map(0, &readRange, &v->readbackMapped)) || !v->readbackMapped) {
        releaseTargets(v);
        return false;
    }

    v->readbackPitch = rowPitch;
    v->width = width;
    v->height = height;
    return true;
}

extern "C" {

VizD3D12* viz_d3d12_create(char* adapterNameOut, int adapterNameCap) {
    VizD3D12* v = new (std::nothrow) VizD3D12();
    if (!v) return nullptr;

    v->hD3D12 = LoadLibraryExW(L"d3d12.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    v->hDXGI = LoadLibraryExW(L"dxgi.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    v->hD3DCompiler = LoadLibraryExW(L"d3dcompiler_47.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!v->hD3D12 || !v->hDXGI || !v->hD3DCompiler) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    auto fnCreateFactory = reinterpret_cast<PFN_CreateDXGIFactory1>(
        reinterpret_cast<void*>(GetProcAddress(v->hDXGI, "CreateDXGIFactory1")));
    auto fnCreateDevice = reinterpret_cast<PFN_D3D12CreateDevice>(
        reinterpret_cast<void*>(GetProcAddress(v->hD3D12, "D3D12CreateDevice")));
    auto fnSerializeRS = reinterpret_cast<PFN_D3D12SerializeRootSignature>(
        reinterpret_cast<void*>(GetProcAddress(v->hD3D12, "D3D12SerializeRootSignature")));
    auto fnCompile = reinterpret_cast<PFN_D3DCompile>(
        reinterpret_cast<void*>(GetProcAddress(v->hD3DCompiler, "D3DCompile")));
    if (!fnCreateFactory || !fnCreateDevice || !fnSerializeRS || !fnCompile) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    IDXGIFactory1* factory = nullptr;
    if (FAILED(fnCreateFactory(IID_IDXGIFactory1, reinterpret_cast<void**>(&factory))) || !factory) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    // Pick the first hardware DXGI adapter that supports Direct3D 12 (skip WARP/software).
    DXGI_ADAPTER_DESC1 chosenDesc = {};
    bool found = false;
    for (UINT i = 0; ; ++i) {
        IDXGIAdapter1* adapter = nullptr;
        if (factory->EnumAdapters1(i, &adapter) == DXGI_ERROR_NOT_FOUND || !adapter) {
            break;
        }
        DXGI_ADAPTER_DESC1 desc = {};
        if (SUCCEEDED(adapter->GetDesc1(&desc)) && (desc.Flags & DXGI_ADAPTER_FLAG_SOFTWARE) == 0) {
            if (SUCCEEDED(fnCreateDevice(adapter, D3D_FEATURE_LEVEL_11_0,
                                         IID_ID3D12Device, reinterpret_cast<void**>(&v->device))) && v->device) {
                chosenDesc = desc;
                found = true;
                adapter->Release();
                break;
            }
        }
        adapter->Release();
    }
    factory->Release();

    if (!found || !v->device) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    D3D12_COMMAND_QUEUE_DESC qd = {};
    qd.Type = D3D12_COMMAND_LIST_TYPE_DIRECT;
    if (FAILED(v->device->CreateCommandQueue(&qd, IID_ID3D12CommandQueue, reinterpret_cast<void**>(&v->queue))) ||
        FAILED(v->device->CreateCommandAllocator(D3D12_COMMAND_LIST_TYPE_DIRECT, IID_ID3D12CommandAllocator, reinterpret_cast<void**>(&v->cmdAlloc))) ||
        FAILED(v->device->CreateCommandList(0, D3D12_COMMAND_LIST_TYPE_DIRECT, v->cmdAlloc, nullptr, IID_ID3D12GraphicsCommandList, reinterpret_cast<void**>(&v->cmdList)))) {
        viz_d3d12_destroy(v);
        return nullptr;
    }
    v->cmdList->Close();

    if (FAILED(v->device->CreateFence(0, D3D12_FENCE_FLAG_NONE, IID_ID3D12Fence, reinterpret_cast<void**>(&v->fence)))) {
        viz_d3d12_destroy(v);
        return nullptr;
    }
    v->fenceEvent = CreateEventW(nullptr, FALSE, FALSE, nullptr);
    if (!v->fenceEvent) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    D3D12_DESCRIPTOR_HEAP_DESC hd = {};
    hd.Type = D3D12_DESCRIPTOR_HEAP_TYPE_RTV;
    hd.NumDescriptors = 1;
    if (FAILED(v->device->CreateDescriptorHeap(&hd, IID_ID3D12DescriptorHeap, reinterpret_cast<void**>(&v->rtvHeap)))) {
        viz_d3d12_destroy(v);
        return nullptr;
    }
    v->rtvHandle = getHeapStartCPU(v->rtvHeap);

    // Root signature with 1 inline root CBV at b0 (pixel shader visibility).
    D3D12_ROOT_PARAMETER rp = {};
    rp.ParameterType = D3D12_ROOT_PARAMETER_TYPE_CBV;
    rp.Descriptor.ShaderRegister = 0;
    rp.Descriptor.RegisterSpace = 0;
    rp.ShaderVisibility = D3D12_SHADER_VISIBILITY_PIXEL;

    D3D12_ROOT_SIGNATURE_DESC rsd = {};
    rsd.NumParameters = 1;
    rsd.pParameters = &rp;
    rsd.Flags = D3D12_ROOT_SIGNATURE_FLAG_DENY_HULL_SHADER_ROOT_ACCESS |
                D3D12_ROOT_SIGNATURE_FLAG_DENY_DOMAIN_SHADER_ROOT_ACCESS |
                D3D12_ROOT_SIGNATURE_FLAG_DENY_GEOMETRY_SHADER_ROOT_ACCESS;

    ID3DBlob* sigBlob = nullptr;
    ID3DBlob* errBlob = nullptr;
    if (FAILED(fnSerializeRS(&rsd, D3D_ROOT_SIGNATURE_VERSION_1, &sigBlob, &errBlob)) || !sigBlob) {
        if (errBlob) errBlob->Release();
        if (sigBlob) sigBlob->Release();
        viz_d3d12_destroy(v);
        return nullptr;
    }
    if (errBlob) { errBlob->Release(); errBlob = nullptr; }

    HRESULT hr = v->device->CreateRootSignature(
        0, sigBlob->GetBufferPointer(), sigBlob->GetBufferSize(),
        IID_ID3D12RootSignature, reinterpret_cast<void**>(&v->rootSig));
    sigBlob->Release();
    if (FAILED(hr) || !v->rootSig) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    ID3DBlob* vsBlob = nullptr;
    ID3DBlob* psBlob = nullptr;
    SIZE_T srcLen = std::strlen(kHLSLSource);

    hr = fnCompile(kHLSLSource, srcLen, "viz.hlsl", nullptr, nullptr,
                   "VSMain", "vs_5_0", D3DCOMPILE_OPTIMIZATION_LEVEL3, 0, &vsBlob, &errBlob);
    if (errBlob) { errBlob->Release(); errBlob = nullptr; }
    if (FAILED(hr) || !vsBlob) {
        if (vsBlob) vsBlob->Release();
        viz_d3d12_destroy(v);
        return nullptr;
    }

    hr = fnCompile(kHLSLSource, srcLen, "viz.hlsl", nullptr, nullptr,
                   "PSMain", "ps_5_0", D3DCOMPILE_OPTIMIZATION_LEVEL3, 0, &psBlob, &errBlob);
    if (errBlob) { errBlob->Release(); errBlob = nullptr; }
    if (FAILED(hr) || !psBlob) {
        vsBlob->Release();
        if (psBlob) psBlob->Release();
        viz_d3d12_destroy(v);
        return nullptr;
    }

    D3D12_GRAPHICS_PIPELINE_STATE_DESC psoDesc = {};
    psoDesc.pRootSignature = v->rootSig;
    psoDesc.VS = { vsBlob->GetBufferPointer(), vsBlob->GetBufferSize() };
    psoDesc.PS = { psBlob->GetBufferPointer(), psBlob->GetBufferSize() };
    psoDesc.BlendState.RenderTarget[0].RenderTargetWriteMask = D3D12_COLOR_WRITE_ENABLE_ALL;
    psoDesc.SampleMask = 0xFFFFFFFFu;
    psoDesc.RasterizerState.FillMode = D3D12_FILL_MODE_SOLID;
    psoDesc.RasterizerState.CullMode = D3D12_CULL_MODE_NONE;
    psoDesc.RasterizerState.DepthClipEnable = FALSE;
    psoDesc.PrimitiveTopologyType = D3D12_PRIMITIVE_TOPOLOGY_TYPE_TRIANGLE;
    psoDesc.NumRenderTargets = 1;
    psoDesc.RTVFormats[0] = DXGI_FORMAT_B8G8R8A8_UNORM;
    psoDesc.SampleDesc.Count = 1;

    hr = v->device->CreateGraphicsPipelineState(&psoDesc, IID_ID3D12PipelineState, reinterpret_cast<void**>(&v->pso));
    psBlob->Release();
    vsBlob->Release();
    if (FAILED(hr) || !v->pso) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    // Persistently mapped 256-byte-aligned constant buffer upload heap.
    UINT64 cbSize = (sizeof(VizD3D12FrameData) + 255u) & ~255u;
    D3D12_HEAP_PROPERTIES upHeap = {};
    upHeap.Type = D3D12_HEAP_TYPE_UPLOAD;
    D3D12_RESOURCE_DESC cbDesc = {};
    cbDesc.Dimension = D3D12_RESOURCE_DIMENSION_BUFFER;
    cbDesc.Width = cbSize;
    cbDesc.Height = 1;
    cbDesc.DepthOrArraySize = 1;
    cbDesc.MipLevels = 1;
    cbDesc.Format = DXGI_FORMAT_UNKNOWN;
    cbDesc.SampleDesc.Count = 1;
    cbDesc.Layout = D3D12_TEXTURE_LAYOUT_ROW_MAJOR;

    if (FAILED(v->device->CreateCommittedResource(
            &upHeap, D3D12_HEAP_FLAG_NONE, &cbDesc,
            D3D12_RESOURCE_STATE_GENERIC_READ, nullptr,
            IID_ID3D12Resource, reinterpret_cast<void**>(&v->cbUpload))) || !v->cbUpload) {
        viz_d3d12_destroy(v);
        return nullptr;
    }
    D3D12_RANGE zeroRead = { 0, 0 };
    if (FAILED(v->cbUpload->Map(0, &zeroRead, &v->cbMapped)) || !v->cbMapped) {
        viz_d3d12_destroy(v);
        return nullptr;
    }

    if (adapterNameOut && adapterNameCap > 0) {
        adapterNameOut[0] = '\0';
        WideCharToMultiByte(CP_UTF8, 0, chosenDesc.Description, -1, adapterNameOut, adapterNameCap, nullptr, nullptr);
        adapterNameOut[adapterNameCap - 1] = '\0';
    }

    return v;
}

int viz_d3d12_render_bgra(VizD3D12* v, const VizD3D12FrameData* data,
                          int width, int height, uint8_t* outBGRA, int outStride) {
    if (!v || !v->device || !v->cbMapped || !data || !outBGRA ||
        width < 16 || height < 16 || width > 8192 || height > 8192 || outStride < width * 4) {
        return 0;
    }
    if (!ensureTargets(v, width, height)) {
        return 0;
    }

    std::memcpy(v->cbMapped, data, sizeof(VizD3D12FrameData));

    if (FAILED(v->cmdAlloc->Reset()) || FAILED(v->cmdList->Reset(v->cmdAlloc, v->pso))) {
        return 0;
    }

    D3D12_RESOURCE_BARRIER toRT = {};
    toRT.Type = D3D12_RESOURCE_BARRIER_TYPE_TRANSITION;
    toRT.Transition.pResource = v->rtTex;
    toRT.Transition.Subresource = D3D12_RESOURCE_BARRIER_ALL_SUBRESOURCES;
    toRT.Transition.StateBefore = D3D12_RESOURCE_STATE_COPY_SOURCE;
    toRT.Transition.StateAfter = D3D12_RESOURCE_STATE_RENDER_TARGET;
    v->cmdList->ResourceBarrier(1, &toRT);

    D3D12_VIEWPORT vp = { 0.0f, 0.0f, static_cast<float>(width), static_cast<float>(height), 0.0f, 1.0f };
    D3D12_RECT sc = { 0, 0, width, height };
    v->cmdList->RSSetViewports(1, &vp);
    v->cmdList->RSSetScissorRects(1, &sc);
    v->cmdList->OMSetRenderTargets(1, &v->rtvHandle, FALSE, nullptr);
    v->cmdList->SetGraphicsRootSignature(v->rootSig);
    v->cmdList->SetGraphicsRootConstantBufferView(0, v->cbUpload->GetGPUVirtualAddress());
    v->cmdList->IASetPrimitiveTopology(D3D_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
    v->cmdList->DrawInstanced(3, 1, 0, 0);

    D3D12_RESOURCE_BARRIER toCopy = {};
    toCopy.Type = D3D12_RESOURCE_BARRIER_TYPE_TRANSITION;
    toCopy.Transition.pResource = v->rtTex;
    toCopy.Transition.Subresource = D3D12_RESOURCE_BARRIER_ALL_SUBRESOURCES;
    toCopy.Transition.StateBefore = D3D12_RESOURCE_STATE_RENDER_TARGET;
    toCopy.Transition.StateAfter = D3D12_RESOURCE_STATE_COPY_SOURCE;
    v->cmdList->ResourceBarrier(1, &toCopy);

    D3D12_TEXTURE_COPY_LOCATION dstLoc = {};
    dstLoc.pResource = v->readbackBuf;
    dstLoc.Type = D3D12_TEXTURE_COPY_TYPE_PLACED_FOOTPRINT;
    dstLoc.PlacedFootprint.Offset = 0;
    dstLoc.PlacedFootprint.Footprint.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
    dstLoc.PlacedFootprint.Footprint.Width = static_cast<UINT>(width);
    dstLoc.PlacedFootprint.Footprint.Height = static_cast<UINT>(height);
    dstLoc.PlacedFootprint.Footprint.Depth = 1;
    dstLoc.PlacedFootprint.Footprint.RowPitch = v->readbackPitch;

    D3D12_TEXTURE_COPY_LOCATION srcLoc = {};
    srcLoc.pResource = v->rtTex;
    srcLoc.Type = D3D12_TEXTURE_COPY_TYPE_SUBRESOURCE_INDEX;
    srcLoc.SubresourceIndex = 0;

    v->cmdList->CopyTextureRegion(&dstLoc, 0, 0, 0, &srcLoc, nullptr);

    if (FAILED(v->cmdList->Close())) {
        return 0;
    }

    ID3D12CommandList* lists[] = { v->cmdList };
    v->queue->ExecuteCommandLists(1, lists);
    if (!waitForGPU(v)) {
        return 0;
    }

    const int rowBytes = width * 4;
    const uint8_t* src = static_cast<const uint8_t*>(v->readbackMapped);
    if (static_cast<int>(v->readbackPitch) == outStride && outStride == rowBytes) {
        std::memcpy(outBGRA, src, static_cast<size_t>(rowBytes) * static_cast<size_t>(height));
    } else {
        for (int y = 0; y < height; ++y) {
            std::memcpy(outBGRA + static_cast<size_t>(y) * static_cast<size_t>(outStride),
                        src + static_cast<size_t>(y) * static_cast<size_t>(v->readbackPitch),
                        static_cast<size_t>(rowBytes));
        }
    }
    return 1;
}

void viz_d3d12_destroy(VizD3D12* v) {
    if (!v) return;
    waitForGPU(v);
    releaseTargets(v);
    if (v->cbMapped && v->cbUpload) {
        D3D12_RANGE zeroWritten = { 0, 0 };
        v->cbUpload->Unmap(0, &zeroWritten);
        v->cbMapped = nullptr;
    }
    if (v->cbUpload) v->cbUpload->Release();
    if (v->pso) v->pso->Release();
    if (v->rootSig) v->rootSig->Release();
    if (v->rtvHeap) v->rtvHeap->Release();
    if (v->fenceEvent) CloseHandle(v->fenceEvent);
    if (v->fence) v->fence->Release();
    if (v->cmdList) v->cmdList->Release();
    if (v->cmdAlloc) v->cmdAlloc->Release();
    if (v->queue) v->queue->Release();
    if (v->device) v->device->Release();
    if (v->hD3DCompiler) FreeLibrary(v->hD3DCompiler);
    if (v->hDXGI) FreeLibrary(v->hDXGI);
    if (v->hD3D12) FreeLibrary(v->hD3D12);
    delete v;
}

} // extern "C"
