#ifndef TENEBRAEFY_VIZ_GL_GPU_H
#define TENEBRAEFY_VIZ_GL_GPU_H

#ifdef __cplusplus
extern "C" {
#endif

typedef struct VizGLFrame {
    float time;
    float beat;
    int mode;
    int dark;
    float bars[64];
    float peaks[64];
    float wave[128];
} VizGLFrame;

// Probes whether a working OpenGL 3.0+ / ES 3.0+ context can be created.
// Returns 1 if OpenGL is available, 0 otherwise (so Software fallback runs).
int viz_gl_available(void);
void* viz_gl_create(void* parentWidget);
void viz_gl_update(void* widget, const VizGLFrame* frame);
void viz_gl_renderer_name(void* widget, char* out, int cap);

#ifdef __cplusplus
}
#endif

#endif // TENEBRAEFY_VIZ_GL_GPU_H
