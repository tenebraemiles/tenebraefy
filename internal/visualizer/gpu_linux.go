//go:build linux

package visualizer

import qt "github.com/mappu/miqt/qt6"

// newGPURenderer selects the preferred hardware visualizer backend on Linux:
// Vulkan -> OpenGL -> Software (via NewRenderer fallback).
func newGPURenderer(parent *qt.QWidget) Renderer {
	if r := newVulkanRenderer(parent); r != nil {
		return r
	}
	if r := newOpenGLRenderer(parent); r != nil {
		return r
	}
	return nil
}
