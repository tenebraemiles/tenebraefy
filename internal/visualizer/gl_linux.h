#ifndef TENEBRAEFY_GL_LINUX_H
#define TENEBRAEFY_GL_LINUX_H

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    float time;
    float beat;
    int   mode;
    int   dark;
    float bars[64];
    float peaks[64];
    float wave[128];
} VizGLFrame;

void* viz_gl_create(void* parentWidget);
void  viz_gl_update(void* widget, const VizGLFrame* frame);
void  viz_gl_renderer_name(void* widget, char* out, int cap);

#ifdef __cplusplus
}
#endif

#endif
