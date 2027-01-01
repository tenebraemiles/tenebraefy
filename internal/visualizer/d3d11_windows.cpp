//go:build windows

#include "d3d11_windows.h"

#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <d3d11.h>
#include <dxgi.h>
#include <d3dcompiler.h>
#include <cstring>
#include <cstdio>
#include <new>

static const GUID kIID_ID3D11Texture2D = {
    0x6f15aaf2, 0xd208, 0x4e89, {0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}
};
static const GUID kIID_IDXGIDevice = {
    0x54ec77fa, 0x1377, 0x44e6, {0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}
};

typedef HRESULT(WINAPI* PFN_D3D11CreateDeviceAndSwapChain)(
    IDXGIAdapter*, D3D_DRIVER_TYPE, HMODULE, UINT,
    const D3D_FEATURE_LEVEL*, UINT, UINT,
    const DXGI_SWAP_CHAIN_DESC*, IDXGISwapChain**,
    ID3D11Device**, D3D_FEATURE_LEVEL*, ID3D11DeviceContext**);

typedef HRESULT(WINAPI* PFN_D3DCompile)(
    LPCVOID, SIZE_T, LPCSTR, const D3D_SHADER_MACRO*, ID3DInclude*,
    LPCSTR, LPCSTR, UINT, UINT, ID3DBlob**, ID3DBlob**);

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
    float2 p = float2((id == 1) ? 3.0 : -1.0, (id == 2) ? 3.0 : -1.0);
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
    float3 c0 = float3(0.118, 0.843, 0.376); // Spotify emerald
    float3 c1 = float3(0.000, 0.831, 1.000); // Luminous cyan
    float3 c2 = float3(0.659, 0.333, 0.969); // Electric violet
    if (t < 0.5) return lerp(c0, c1, t * 2.0);
    return lerp(c1, c2, (t - 0.5) * 2.0);
}

float3 renderBars(float2 uv, float2 res, float time, float beat, bool dark) {
    float3 bg = dark
        ? lerp(float3(0.032, 0.038, 0.056), float3(0.058, 0.064, 0.095), 1.0 - uv.y)
        : lerp(float3(0.935, 0.945, 0.965), float3(0.975, 0.980, 0.992), 1.0 - uv.y);

    // Subtle bass-reactive ambient aurora glow.
    float2 center = float2(0.5, 0.72);
    float dGlow = length((uv - center) * float2(1.0, 1.6));
    float3 auraCol = lerp(float3(0.118, 0.843, 0.376), float3(0.45, 0.28, 0.92), 0.5 + 0.5 * sin(time * 0.45));
    bg += auraCol * exp(-dGlow * 2.6) * (dark ? (0.12 + beat * 0.18) : (0.04 + beat * 0.07));

    float padX = 0.035;
    float baseY = 0.74;
    float maxH  = 0.62;
    float reflH = 0.20;

    // Subtle horizontal baseline.
    float baseDist = abs(uv.y - baseY) * res.y;
    if (uv.x >= padX && uv.x <= 1.0 - padX) {
        bg = lerp(bg, dark ? float3(0.28, 0.34, 0.44) : float3(0.70, 0.74, 0.82), (1.0 - smoothstep(0.0, 1.5, baseDist)) * 0.55);
    }

    if (uv.x < padX || uv.x > 1.0 - padX) {
        return bg;
    }

    float nx = (uv.x - padX) / (1.0 - 2.0 * padX);
    float fIdx = nx * 64.0;
    int idx = clamp((int)floor(fIdx), 0, 63);
    float cellX = frac(fIdx); // 0..1 within bar slot
    float bar = getBar(idx);
    float peak = getPeak(idx);
    float t = (float)idx / 63.0;
    float3 col = spectrumColor(t);

    // Horizontal bar mask with smooth antialiasing.
    float margin = 0.15;
    float aaX = max(1.0 / (res.x * (1.0 - 2.0 * padX) / 64.0), 0.02);
    float maskX = smoothstep(margin - aaX, margin + aaX, cellX) *
                  smoothstep(margin - aaX, margin + aaX, 1.0 - cellX);

    float barH = max(bar * maxH, 3.0 / res.y);
    float topY = baseY - barH;
    float aaY = 1.5 / res.y;

    // Main bar body (above baseline).
    if (uv.y <= baseY + aaY) {
        float maskY = smoothstep(topY - aaY, topY + aaY, uv.y) *
                      (1.0 - smoothstep(baseY - aaY, baseY + aaY, uv.y));
        float verticalGrad = saturate((baseY - uv.y) / max(barH, 0.001));
        float3 barCol = lerp(col * 0.62, col * 1.18 + float3(0.08, 0.08, 0.08), verticalGrad);
        float barMask = maskX * maskY;
        bg = lerp(bg, barCol, barMask);

        // Volumetric soft neon halo around active bars.
        float distY = max(0.0, topY - uv.y);
        float glow = exp(-distY * 22.0) * bar * (dark ? 0.26 : 0.09);
        bg += col * glow * smoothstep(0.0, 0.5, 1.0 - abs(cellX - 0.5) * 2.0);
    }

    // Mirror floor reflection (below baseline).
    if (uv.y > baseY) {
        float rH = max(bar * reflH, 2.0 / res.y);
        float rBot = baseY + rH;
        float rMaskY = smoothstep(baseY, baseY + aaY * 2.0, uv.y) *
                       (1.0 - smoothstep(rBot - aaY, rBot + aaY, uv.y));
        float fade = pow(saturate(1.0 - (uv.y - baseY) / max(rH, 0.001)), 1.7);
        bg = lerp(bg, col, maskX * rMaskY * fade * (dark ? 0.32 : 0.18));
    }

    // Floating glowing peak-hold cap.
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

    // Layered glowing spectrum aurora ribbon.
    if (uv.y >= specY && uv.y <= midY) {
        float t = saturate((midY - uv.y) / max(midY - specY, 0.001));
        float alpha = (dark ? 0.42 : 0.24) * pow(t, 0.65);
        bg = lerp(bg, col, alpha);
    }
    // Mirror ribbon below centerline.
    float mirY = midY + specVal * 0.16;
    if (uv.y > midY && uv.y <= mirY) {
        float t = saturate(1.0 - (uv.y - midY) / max(mirY - midY, 0.001));
        bg = lerp(bg, col, t * (dark ? 0.20 : 0.10));
    }

    // Glowing spectrum crest line.
    float dSpec = abs(uv.y - specY) * res.y;
    bg += col * exp(-dSpec * 0.35) * (dark ? 0.85 : 0.55);
    bg = lerp(bg, saturate(col + 0.25), 1.0 - smoothstep(0.4, 2.0, dSpec));

    // Secondary harmonic trail.
    float specVal2 = sampleBarSmooth(saturate(uv.x * 0.92 + 0.04)) * 0.72;
    float specY2 = midY - specVal2 * 0.38 - 0.02 * sin(uv.x * 10.0 + time * 2.2);
    float dSpec2 = abs(uv.y - specY2) * res.y;
    float3 col2 = spectrumColor(frac(uv.x + 0.25));
    bg += col2 * exp(-dSpec2 * 0.28) * (dark ? 0.45 : 0.25);

    // Real-time oscilloscope waveform overlay.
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
    float angle = atan2(p.y, p.x); // -pi .. pi
    float normAng = frac((angle + 1.5707963) / 6.2831853 + 1.0); // 0 at top

    // Mirror frequency symmetrically left/right around the vertical axis for dramatic balance.
    float symT = (normAng < 0.5) ? (normAng * 2.0) : ((1.0 - normAng) * 2.0);
    float fIdx = symT * 63.0;
    int idx = clamp((int)floor(fIdx), 0, 63);
    float bar = sampleBarSmooth(symT);
    float peak = getPeak(idx);

    float baseR = 0.195 + beat * 0.032;
    float maxRay = 0.235;
    float3 col = spectrumColor(symT);

    // Ambient eclipse corona halo.
    float halo = exp(-abs(r - baseR) * 14.0) * (0.35 + beat * 0.55);
    bg += col * halo * (dark ? 0.55 : 0.22);

    // 64 discrete radial spectrum rays.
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

    // Orbiting peak-hold dots.
    if (peak > 0.02) {
        float pkR = rayStart + peak * maxRay + 0.012;
        float pkMask = (1.0 - smoothstep(0.002, 0.0065, abs(r - pkR))) * rayMaskAng;
        bg = lerp(bg, saturate(col + 0.35), pkMask);
    }

    // Inner obsidian eclipse disc + luminous emerald crescent rim.
    float discMask = 1.0 - smoothstep(baseR - aaR, baseR + aaR, r);
    float3 coreCol = dark
        ? lerp(float3(0.045, 0.068, 0.062), float3(0.022, 0.025, 0.040), saturate(r / baseR))
        : float3(0.985, 0.990, 0.995);
    bg = lerp(bg, coreCol, discMask);

    // Inner waveform ring inside the eclipse core.
    float wave = sampleWaveSmooth(normAng);
    float wR = baseR * 0.58 + wave * 0.045;
    float wDist = abs(r - wR);
    bg = lerp(bg, float3(0.118, 0.843, 0.376), (1.0 - smoothstep(0.0012, 0.005, wDist)) * discMask * 0.85);

    // Crisp glowing outer eclipse ring.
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

struct VizD3D11 {
    HMODULE hD3D11 = nullptr;
    HMODULE hD3DCompiler = nullptr;
    ID3D11Device* device = nullptr;
    ID3D11DeviceContext* ctx = nullptr;
    IDXGISwapChain* swap = nullptr;
    ID3D11RenderTargetView* rtv = nullptr;
    ID3D11VertexShader* vs = nullptr;
    ID3D11PixelShader* ps = nullptr;
    ID3D11Buffer* cb = nullptr;
    int width = 0;
    int height = 0;
};

static bool createRTV(VizD3D11* v) {
    if (v->rtv) {
        v->rtv->Release();
        v->rtv = nullptr;
    }
    ID3D11Texture2D* backBuf = nullptr;
    HRESULT hr = v->swap->GetBuffer(0, kIID_ID3D11Texture2D, reinterpret_cast<void**>(&backBuf));
    if (FAILED(hr) || !backBuf) return false;
    hr = v->device->CreateRenderTargetView(backBuf, nullptr, &v->rtv);
    backBuf->Release();
    return SUCCEEDED(hr) && v->rtv != nullptr;
}

extern "C" {

VizD3D11* viz_d3d11_create(uintptr_t hwnd, int width, int height, char* adapterNameOut, int adapterNameCap) {
    if (!hwnd) return nullptr;
    if (width < 16) width = 64;
    if (height < 16) height = 64;

    VizD3D11* v = new (std::nothrow) VizD3D11();
    if (!v) return nullptr;

    v->hD3D11 = LoadLibraryW(L"d3d11.dll");
    v->hD3DCompiler = LoadLibraryW(L"d3dcompiler_47.dll");
    if (!v->hD3D11 || !v->hD3DCompiler) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    auto fnCreate = reinterpret_cast<PFN_D3D11CreateDeviceAndSwapChain>(
        reinterpret_cast<void*>(GetProcAddress(v->hD3D11, "D3D11CreateDeviceAndSwapChain")));
    auto fnCompile = reinterpret_cast<PFN_D3DCompile>(
        reinterpret_cast<void*>(GetProcAddress(v->hD3DCompiler, "D3DCompile")));
    if (!fnCreate || !fnCompile) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    DXGI_SWAP_CHAIN_DESC sd = {};
    sd.BufferCount = 2;
    sd.BufferDesc.Width = static_cast<UINT>(width);
    sd.BufferDesc.Height = static_cast<UINT>(height);
    sd.BufferDesc.Format = DXGI_FORMAT_R8G8B8A8_UNORM;
    sd.BufferDesc.RefreshRate.Numerator = 60;
    sd.BufferDesc.RefreshRate.Denominator = 1;
    sd.BufferUsage = DXGI_USAGE_RENDER_TARGET_OUTPUT;
    sd.OutputWindow = reinterpret_cast<HWND>(hwnd);
    sd.SampleDesc.Count = 1;
    sd.Windowed = TRUE;
    sd.SwapEffect = DXGI_SWAP_EFFECT_DISCARD;

    D3D_FEATURE_LEVEL levels[] = {
        D3D_FEATURE_LEVEL_11_0,
        D3D_FEATURE_LEVEL_10_1,
        D3D_FEATURE_LEVEL_10_0
    };
    D3D_FEATURE_LEVEL chosen = D3D_FEATURE_LEVEL_11_0;

    HRESULT hr = fnCreate(
        nullptr, D3D_DRIVER_TYPE_HARDWARE, nullptr, 0,
        levels, 3, D3D11_SDK_VERSION,
        &sd, &v->swap, &v->device, &chosen, &v->ctx);
    if (FAILED(hr) || !v->device || !v->ctx || !v->swap) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    v->width = width;
    v->height = height;

    if (!createRTV(v)) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    // Compile HLSL VS and PS at runtime.
    ID3DBlob* vsBlob = nullptr;
    ID3DBlob* psBlob = nullptr;
    ID3DBlob* errBlob = nullptr;
    SIZE_T srcLen = std::strlen(kHLSLSource);

    hr = fnCompile(kHLSLSource, srcLen, "viz.hlsl", nullptr, nullptr,
                   "VSMain", "vs_4_0", D3DCOMPILE_OPTIMIZATION_LEVEL3, 0, &vsBlob, &errBlob);
    if (errBlob) { errBlob->Release(); errBlob = nullptr; }
    if (FAILED(hr) || !vsBlob) {
        if (vsBlob) vsBlob->Release();
        viz_d3d11_destroy(v);
        return nullptr;
    }

    hr = fnCompile(kHLSLSource, srcLen, "viz.hlsl", nullptr, nullptr,
                   "PSMain", "ps_4_0", D3DCOMPILE_OPTIMIZATION_LEVEL3, 0, &psBlob, &errBlob);
    if (errBlob) { errBlob->Release(); errBlob = nullptr; }
    if (FAILED(hr) || !psBlob) {
        vsBlob->Release();
        if (psBlob) psBlob->Release();
        viz_d3d11_destroy(v);
        return nullptr;
    }

    hr = v->device->CreateVertexShader(vsBlob->GetBufferPointer(), vsBlob->GetBufferSize(), nullptr, &v->vs);
    vsBlob->Release();
    if (FAILED(hr)) {
        psBlob->Release();
        viz_d3d11_destroy(v);
        return nullptr;
    }

    hr = v->device->CreatePixelShader(psBlob->GetBufferPointer(), psBlob->GetBufferSize(), nullptr, &v->ps);
    psBlob->Release();
    if (FAILED(hr)) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    D3D11_BUFFER_DESC cbd = {};
    cbd.ByteWidth = sizeof(VizFrameData);
    cbd.Usage = D3D11_USAGE_DYNAMIC;
    cbd.BindFlags = D3D11_BIND_CONSTANT_BUFFER;
    cbd.CPUAccessFlags = D3D11_CPU_ACCESS_WRITE;
    hr = v->device->CreateBuffer(&cbd, nullptr, &v->cb);
    if (FAILED(hr) || !v->cb) {
        viz_d3d11_destroy(v);
        return nullptr;
    }

    // Query GPU adapter description for UI badge.
    if (adapterNameOut && adapterNameCap > 0) {
        adapterNameOut[0] = '\0';
        IDXGIDevice* dxgiDev = nullptr;
        if (SUCCEEDED(v->device->QueryInterface(kIID_IDXGIDevice, reinterpret_cast<void**>(&dxgiDev))) && dxgiDev) {
            IDXGIAdapter* adapter = nullptr;
            if (SUCCEEDED(dxgiDev->GetAdapter(&adapter)) && adapter) {
                DXGI_ADAPTER_DESC desc = {};
                if (SUCCEEDED(adapter->GetDesc(&desc))) {
                    WideCharToMultiByte(CP_UTF8, 0, desc.Description, -1, adapterNameOut, adapterNameCap, nullptr, nullptr);
                    adapterNameOut[adapterNameCap - 1] = '\0';
                }
                adapter->Release();
            }
            dxgiDev->Release();
        }
    }

    return v;
}

void viz_d3d11_resize(VizD3D11* v, int width, int height) {
    if (!v || !v->swap || width < 16 || height < 16) return;
    if (width == v->width && height == v->height) return;

    v->ctx->OMSetRenderTargets(0, nullptr, nullptr);
    if (v->rtv) {
        v->rtv->Release();
        v->rtv = nullptr;
    }
    if (SUCCEEDED(v->swap->ResizeBuffers(0, static_cast<UINT>(width), static_cast<UINT>(height), DXGI_FORMAT_UNKNOWN, 0))) {
        v->width = width;
        v->height = height;
        createRTV(v);
    }
}

int viz_d3d11_render(VizD3D11* v, const VizFrameData* data) {
    if (!v || !v->ctx || !v->rtv || !v->cb || !data) return 0;

    D3D11_MAPPED_SUBRESOURCE mapped = {};
    if (FAILED(v->ctx->Map(v->cb, 0, D3D11_MAP_WRITE_DISCARD, 0, &mapped))) {
        return 0;
    }
    std::memcpy(mapped.pData, data, sizeof(VizFrameData));
    v->ctx->Unmap(v->cb, 0);

    D3D11_VIEWPORT vp = {};
    vp.Width = static_cast<float>(v->width);
    vp.Height = static_cast<float>(v->height);
    vp.MaxDepth = 1.0f;

    v->ctx->OMSetRenderTargets(1, &v->rtv, nullptr);
    v->ctx->RSSetViewports(1, &vp);
    v->ctx->IASetInputLayout(nullptr);
    v->ctx->IASetPrimitiveTopology(D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
    v->ctx->VSSetShader(v->vs, nullptr, 0);
    v->ctx->PSSetShader(v->ps, nullptr, 0);
    v->ctx->PSSetConstantBuffers(0, 1, &v->cb);
    v->ctx->Draw(3, 0);

    HRESULT hr = v->swap->Present(0, 0);
    return SUCCEEDED(hr) ? 1 : 0;
}

void viz_d3d11_destroy(VizD3D11* v) {
    if (!v) return;
    if (v->ctx) v->ctx->ClearState();
    if (v->cb) v->cb->Release();
    if (v->ps) v->ps->Release();
    if (v->vs) v->vs->Release();
    if (v->rtv) v->rtv->Release();
    if (v->swap) v->swap->Release();
    if (v->ctx) v->ctx->Release();
    if (v->device) v->device->Release();
    if (v->hD3DCompiler) FreeLibrary(v->hD3DCompiler);
    if (v->hD3D11) FreeLibrary(v->hD3D11);
    delete v;
}

} // extern "C"
