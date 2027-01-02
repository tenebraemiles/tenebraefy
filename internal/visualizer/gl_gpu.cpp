//go:build linux || windows

#include "gl_gpu.h"

#include <QOffscreenSurface>
#include <QOpenGLContext>
#include <QOpenGLFunctions>
#include <QOpenGLShaderProgram>
#include <QOpenGLVertexArrayObject>
#include <QOpenGLWidget>
#include <QSurfaceFormat>
#include <QVector2D>
#include <QWidget>
#include <cstring>
#include <string>

static const char* kGLVertCore = R"GLSL(
#version 330 core
out vec2 vUV;
void main() {
    vec2 p = vec2((gl_VertexID == 1) ? 3.0 : -1.0, (gl_VertexID == 2) ? 3.0 : -1.0);
    gl_Position = vec4(p, 0.0, 1.0);
    vUV = vec2(p.x * 0.5 + 0.5, 0.5 - p.y * 0.5);
}
)GLSL";

static const char* kGLVertES = R"GLSL(
#version 300 es
precision highp float;
out vec2 vUV;
void main() {
    vec2 p = vec2((gl_VertexID == 1) ? 3.0 : -1.0, (gl_VertexID == 2) ? 3.0 : -1.0);
    gl_Position = vec4(p, 0.0, 1.0);
    vUV = vec2(p.x * 0.5 + 0.5, 0.5 - p.y * 0.5);
}
)GLSL";

static const char* kGLFragBody = R"GLSL(
in vec2 vUV;
out vec4 fragColor;

uniform vec2  uRes;
uniform float uTime;
uniform float uBeat;
uniform int   uMode;
uniform int   uDark;
uniform float uBars[64];
uniform float uPeaks[64];
uniform float uWave[128];

float sampleBarSmooth(float t) {
    float f = clamp(t, 0.0, 1.0) * 63.0;
    int i0 = int(floor(f));
    int i1 = min(i0 + 1, 63);
    return mix(uBars[i0], uBars[i1], fract(f));
}

float sampleWaveSmooth(float t) {
    float f = clamp(t, 0.0, 1.0) * 127.0;
    int i0 = int(floor(f));
    int i1 = min(i0 + 1, 127);
    return mix(uWave[i0], uWave[i1], fract(f));
}

vec3 spectrumColor(float t) {
    vec3 c0 = vec3(0.118, 0.843, 0.376);
    vec3 c1 = vec3(0.000, 0.831, 1.000);
    vec3 c2 = vec3(0.659, 0.333, 0.969);
    if (t < 0.5) return mix(c0, c1, t * 2.0);
    return mix(c1, c2, (t - 0.5) * 2.0);
}

vec3 renderBars(vec2 uv, vec2 res, float time, float beat, bool dark) {
    vec3 bg = dark
        ? mix(vec3(0.032, 0.038, 0.056), vec3(0.058, 0.064, 0.095), 1.0 - uv.y)
        : mix(vec3(0.935, 0.945, 0.965), vec3(0.975, 0.980, 0.992), 1.0 - uv.y);

    vec2 center = vec2(0.5, 0.72);
    float dGlow = length((uv - center) * vec2(1.0, 1.6));
    vec3 auraCol = mix(vec3(0.118, 0.843, 0.376), vec3(0.45, 0.28, 0.92), 0.5 + 0.5 * sin(time * 0.45));
    bg += auraCol * exp(-dGlow * 2.6) * (dark ? (0.12 + beat * 0.18) : (0.04 + beat * 0.07));

    float padX = 0.035;
    float baseY = 0.74;
    float maxH  = 0.62;
    float reflH = 0.20;

    float baseDist = abs(uv.y - baseY) * res.y;
    if (uv.x >= padX && uv.x <= 1.0 - padX) {
        bg = mix(bg, dark ? vec3(0.28, 0.34, 0.44) : vec3(0.70, 0.74, 0.82), (1.0 - smoothstep(0.0, 1.5, baseDist)) * 0.55);
    }
    if (uv.x < padX || uv.x > 1.0 - padX) return bg;

    float nx = (uv.x - padX) / (1.0 - 2.0 * padX);
    float fIdx = nx * 64.0;
    int idx = clamp(int(floor(fIdx)), 0, 63);
    float cellX = fract(fIdx);
    float bar = uBars[idx];
    float peak = uPeaks[idx];
    float t = float(idx) / 63.0;
    vec3 col = spectrumColor(t);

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
        float verticalGrad = clamp((baseY - uv.y) / max(barH, 0.001), 0.0, 1.0);
        vec3 barCol = mix(col * 0.62, col * 1.18 + vec3(0.08), verticalGrad);
        bg = mix(bg, barCol, maskX * maskY);

        float distY = max(0.0, topY - uv.y);
        float glow = exp(-distY * 22.0) * bar * (dark ? 0.26 : 0.09);
        bg += col * glow * smoothstep(0.0, 0.5, 1.0 - abs(cellX - 0.5) * 2.0);
    }

    if (uv.y > baseY) {
        float rH = max(bar * reflH, 2.0 / res.y);
        float rBot = baseY + rH;
        float rMaskY = smoothstep(baseY, baseY + aaY * 2.0, uv.y) *
                       (1.0 - smoothstep(rBot - aaY, rBot + aaY, uv.y));
        float fade = pow(clamp(1.0 - (uv.y - baseY) / max(rH, 0.001), 0.0, 1.0), 1.7);
        bg = mix(bg, col, maskX * rMaskY * fade * (dark ? 0.32 : 0.18));
    }

    if (peak > 0.015) {
        float pkY = baseY - peak * maxH - (3.5 / res.y);
        float pkHalf = 1.6 / res.y;
        float pkMaskY = 1.0 - smoothstep(pkHalf - aaY, pkHalf + aaY, abs(uv.y - pkY));
        vec3 pkCol = clamp(col + vec3(0.28), 0.0, 1.0);
        bg = mix(bg, pkCol, maskX * pkMaskY);
    }

    return bg;
}

vec3 renderAurora(vec2 uv, vec2 res, float time, float beat, bool dark) {
    vec3 bg = dark
        ? mix(vec3(0.025, 0.032, 0.055), vec3(0.055, 0.048, 0.095), uv.y)
        : mix(vec3(0.94, 0.955, 0.975), vec3(0.98, 0.985, 0.995), uv.y);

    float midY = 0.56;
    float specVal = sampleBarSmooth(uv.x);
    float specY = midY - specVal * 0.42;
    vec3 col = spectrumColor(uv.x);

    if (uv.y >= specY && uv.y <= midY) {
        float t = clamp((midY - uv.y) / max(midY - specY, 0.001), 0.0, 1.0);
        bg = mix(bg, col, (dark ? 0.42 : 0.24) * pow(t, 0.65));
    }
    float mirY = midY + specVal * 0.16;
    if (uv.y > midY && uv.y <= mirY) {
        float t = clamp(1.0 - (uv.y - midY) / max(mirY - midY, 0.001), 0.0, 1.0);
        bg = mix(bg, col, t * (dark ? 0.20 : 0.10));
    }

    float dSpec = abs(uv.y - specY) * res.y;
    bg += col * exp(-dSpec * 0.35) * (dark ? 0.85 : 0.55);
    bg = mix(bg, clamp(col + 0.25, 0.0, 1.0), 1.0 - smoothstep(0.4, 2.0, dSpec));

    float specVal2 = sampleBarSmooth(clamp(uv.x * 0.92 + 0.04, 0.0, 1.0)) * 0.72;
    float specY2 = midY - specVal2 * 0.38 - 0.02 * sin(uv.x * 10.0 + time * 2.2);
    float dSpec2 = abs(uv.y - specY2) * res.y;
    vec3 col2 = spectrumColor(fract(uv.x + 0.25));
    bg += col2 * exp(-dSpec2 * 0.28) * (dark ? 0.45 : 0.25);

    float wave = sampleWaveSmooth(uv.x);
    float waveY = midY + wave * 0.28;
    float dWave = abs(uv.y - waveY) * res.y;
    vec3 waveCol = dark ? vec3(0.45, 0.96, 1.0) : vec3(0.0, 0.44, 0.82);
    bg += waveCol * exp(-dWave * 0.42) * (dark ? (0.75 + beat * 0.35) : 0.40);
    bg = mix(bg, waveCol, 1.0 - smoothstep(0.5, 2.2, dWave));

    return bg;
}

vec3 renderEclipse(vec2 uv, vec2 res, float time, float beat, bool dark) {
    vec3 bg = dark
        ? vec3(0.028, 0.033, 0.052)
        : vec3(0.945, 0.955, 0.972);

    float aspect = res.x / max(res.y, 1.0);
    vec2 p = (uv - 0.5) * vec2(aspect, 1.0);
    float r = length(p);
    float angle = atan(p.y, p.x);
    float normAng = fract((angle + 1.5707963) / 6.2831853 + 1.0);

    float symT = (normAng < 0.5) ? (normAng * 2.0) : ((1.0 - normAng) * 2.0);
    int idx = clamp(int(floor(symT * 63.0)), 0, 63);
    float bar = sampleBarSmooth(symT);
    float peak = uPeaks[idx];

    float baseR = 0.195 + beat * 0.032;
    float maxRay = 0.235;
    vec3 col = spectrumColor(symT);

    float halo = exp(-abs(r - baseR) * 14.0) * (0.35 + beat * 0.55);
    bg += col * halo * (dark ? 0.55 : 0.22);

    float raySlot = fract(normAng * 64.0);
    float rayMaskAng = smoothstep(0.16, 0.28, raySlot) * smoothstep(0.16, 0.28, 1.0 - raySlot);
    float rayStart = baseR + 0.012;
    float rayEnd = rayStart + max(bar * maxRay, 0.008);
    float aaR = 2.0 / min(res.x, res.y);
    float rayMaskR = smoothstep(rayStart - aaR, rayStart + aaR, r) *
                     (1.0 - smoothstep(rayEnd - aaR, rayEnd + aaR, r));
    float gradR = clamp((r - rayStart) / max(rayEnd - rayStart, 0.001), 0.0, 1.0);
    vec3 rayCol = mix(col * 0.72, clamp(col + 0.22, 0.0, 1.0), gradR);
    bg = mix(bg, rayCol, rayMaskAng * rayMaskR);

    if (peak > 0.02) {
        float pkR = rayStart + peak * maxRay + 0.012;
        float pkMask = (1.0 - smoothstep(0.002, 0.0065, abs(r - pkR))) * rayMaskAng;
        bg = mix(bg, clamp(col + 0.35, 0.0, 1.0), pkMask);
    }

    float discMask = 1.0 - smoothstep(baseR - aaR, baseR + aaR, r);
    vec3 coreCol = dark
        ? mix(vec3(0.045, 0.068, 0.062), vec3(0.022, 0.025, 0.040), clamp(r / baseR, 0.0, 1.0))
        : vec3(0.985, 0.990, 0.995);
    bg = mix(bg, coreCol, discMask);

    float wave = sampleWaveSmooth(normAng);
    float wR = baseR * 0.58 + wave * 0.045;
    float wDist = abs(r - wR);
    bg = mix(bg, vec3(0.118, 0.843, 0.376), (1.0 - smoothstep(0.0012, 0.005, wDist)) * discMask * 0.85);

    float ring = 1.0 - smoothstep(0.0015, 0.0065, abs(r - baseR));
    vec3 rimCol = mix(vec3(0.118, 0.843, 0.376), vec3(0.0, 0.831, 1.0), 0.5 + 0.5 * sin(angle * 2.0 - time * 1.4));
    bg = mix(bg, rimCol, ring * (0.75 + beat * 0.25));

    return bg;
}

void main() {
    vec2 res = max(uRes, vec2(1.0));
    bool dark = (uDark != 0);
    vec3 col;
    if (uMode == 1) {
        col = renderAurora(vUV, res, uTime, uBeat, dark);
    } else if (uMode == 2) {
        col = renderEclipse(vUV, res, uTime, uBeat, dark);
    } else {
        col = renderBars(vUV, res, uTime, uBeat, dark);
    }
    fragColor = vec4(clamp(col, 0.0, 1.0), 1.0);
}
)GLSL";

class VizGLWidget : public QOpenGLWidget, protected QOpenGLFunctions {
public:
    explicit VizGLWidget(QWidget* parent = nullptr) : QOpenGLWidget(parent) {
        std::memset(&frame_, 0, sizeof(frame_));
        frame_.dark = 1;
        setMinimumSize(160, 120);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Expanding);
    }

    ~VizGLWidget() override {
        makeCurrent();
        vao_.destroy();
        prog_.removeAllShaders();
        doneCurrent();
    }

    void setFrame(const VizGLFrame& f) {
        frame_ = f;
        update();
    }

    std::string rendererName() const {
        return rendererName_;
    }

protected:
    void initializeGL() override {
        initializeOpenGLFunctions();

        const char* glRend = reinterpret_cast<const char*>(glGetString(GL_RENDERER));
        if (glRend && glRend[0]) {
            rendererName_ = glRend;
        }

        bool isES = QOpenGLContext::currentContext() && QOpenGLContext::currentContext()->isOpenGLES();
        const char* vsrc = isES ? kGLVertES : kGLVertCore;
        std::string fsrc = isES
            ? std::string("#version 300 es\nprecision highp float;\n") + kGLFragBody
            : std::string("#version 330 core\n") + kGLFragBody;

        if (!prog_.addShaderFromSourceCode(QOpenGLShader::Vertex, vsrc)) return;
        if (!prog_.addShaderFromSourceCode(QOpenGLShader::Fragment, fsrc.c_str())) return;
        if (!prog_.link()) return;

        vao_.create();
        locRes_   = prog_.uniformLocation("uRes");
        locTime_  = prog_.uniformLocation("uTime");
        locBeat_  = prog_.uniformLocation("uBeat");
        locMode_  = prog_.uniformLocation("uMode");
        locDark_  = prog_.uniformLocation("uDark");
        locBars_  = prog_.uniformLocation("uBars");
        locPeaks_ = prog_.uniformLocation("uPeaks");
        locWave_  = prog_.uniformLocation("uWave");
        ready_ = true;
    }

    void paintGL() override {
        if (!ready_) {
            glClearColor(0.03f, 0.04f, 0.06f, 1.0f);
            glClear(GL_COLOR_BUFFER_BIT);
            return;
        }
        const qreal dpr = devicePixelRatioF();
        const int pxW = qMax(1, int(width() * dpr + 0.5));
        const int pxH = qMax(1, int(height() * dpr + 0.5));
        glViewport(0, 0, pxW, pxH);

        prog_.bind();
        if (vao_.isCreated()) vao_.bind();

        prog_.setUniformValue(locRes_, QVector2D(float(pxW), float(pxH)));
        prog_.setUniformValue(locTime_, frame_.time);
        prog_.setUniformValue(locBeat_, frame_.beat);
        prog_.setUniformValue(locMode_, frame_.mode);
        prog_.setUniformValue(locDark_, frame_.dark);
        prog_.setUniformValueArray(locBars_, frame_.bars, 64, 1);
        prog_.setUniformValueArray(locPeaks_, frame_.peaks, 64, 1);
        prog_.setUniformValueArray(locWave_, frame_.wave, 128, 1);

        glDrawArrays(GL_TRIANGLES, 0, 3);

        if (vao_.isCreated()) vao_.release();
        prog_.release();
    }

private:
    QOpenGLShaderProgram prog_;
    QOpenGLVertexArrayObject vao_;
    VizGLFrame frame_;
    std::string rendererName_;
    int locRes_ = -1;
    int locTime_ = -1;
    int locBeat_ = -1;
    int locMode_ = -1;
    int locDark_ = -1;
    int locBars_ = -1;
    int locPeaks_ = -1;
    int locWave_ = -1;
    bool ready_ = false;
};

extern "C" {

int viz_gl_available(void) {
    QOpenGLContext ctx;
    if (!ctx.create()) {
        return 0;
    }
    QOffscreenSurface surf;
    surf.setFormat(ctx.format());
    surf.create();
    if (!surf.isValid() || !ctx.makeCurrent(&surf)) {
        return 0;
    }
    const QSurfaceFormat fmt = ctx.format();
    const bool ok = ctx.isOpenGLES()
        ? (fmt.majorVersion() >= 3)
        : (fmt.majorVersion() > 3 || (fmt.majorVersion() == 3 && fmt.minorVersion() >= 3));
    ctx.doneCurrent();
    return ok ? 1 : 0;
}

void* viz_gl_create(void* parentWidget) {
    return new VizGLWidget(static_cast<QWidget*>(parentWidget));
}

void viz_gl_update(void* widget, const VizGLFrame* frame) {
    if (!widget || !frame) return;
    static_cast<VizGLWidget*>(widget)->setFrame(*frame);
}

void viz_gl_renderer_name(void* widget, char* out, int cap) {
    if (!out || cap <= 0) return;
    out[0] = '\0';
    if (!widget) return;
    std::string name = static_cast<VizGLWidget*>(widget)->rendererName();
    if (!name.empty()) {
        std::strncpy(out, name.c_str(), static_cast<size_t>(cap - 1));
        out[cap - 1] = '\0';
    }
}

} // extern "C"
