//go:build windows

package visualizer

import qt "github.com/mappu/miqt/qt6"

// newGPURenderer selects the preferred hardware visualizer backend on Windows:
// Direct3D 12 -> Vulkan -> OpenGL -> Software (via NewRenderer fallback).
func newGPURenderer(parent *qt.QWidget) Renderer {
	if r := newD3D12Renderer(parent); r != nil {
		return r
	}
	if r := newVulkanRenderer(parent); r != nil {
		return r
	}
	if r := newOpenGLRenderer(parent); r != nil {
		return r
	}
	return nil
}
