// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"fmt"
	"time"
	"unsafe"

	"gioui.org/gpu"
	"gioui.org/internal/d3d11"
)

type d3d11Context struct {
	win *window
	dev *d3d11.Device
	ctx *d3d11.DeviceContext

	swchain       *d3d11.IDXGISwapChain
	renderTarget  *d3d11.RenderTargetView
	width, height int

	// FlashKit diag (Patch 2): Present sync interval from
	// FLASHKIT_PRESENT_SYNC (1 = Gio default), present counter.
	syncInterval int
	presents     int
}

const debugDirectX = false

func init() {
	drivers = append(drivers, gpuAPI{
		priority: 1,
		initializer: func(w *window) (context, error) {
			hwnd, _, _ := w.HWND()
			var flags uint32
			if debugDirectX {
				flags |= d3d11.CREATE_DEVICE_DEBUG
			}
			// FlashKit diag (Patch 2 + Patch 3): try the configured
			// driver types in order (hardware, then WARP by
			// default; WARP first with FLASHKIT_D3D11_DRIVER=warp).
			// Gio upstream tries hardware only and has no software
			// fallback; the WARP retry is what saves the app under
			// Winlator, where hardware CreateDevice fails with
			// 0x80070057.
			var dev *d3d11.Device
			var ctx *d3d11.DeviceContext
			var featLvl uint32
			var lastErr error
			drivers := diagD3D11DriverTypes()
			for i, driverType := range drivers {
				dev, ctx, featLvl, lastErr = d3d11.CreateDevice(
					driverType,
					flags,
				)
				diagLogf("d3d11 CreateDevice driver=%d feat=0x%x err=%v", driverType, featLvl, lastErr)
				if lastErr == nil {
					break
				}
				if i+1 < len(drivers) {
					diagLogf("d3d11 CreateDevice driver=%d failed, falling back to driver=%d", driverType, drivers[i+1])
				}
				dev, ctx = nil, nil
			}
			if lastErr != nil {
				return nil, fmt.Errorf("NewContext: %v", lastErr)
			}
			swchain, err := d3d11.CreateSwapChain(dev, hwnd)
			diagLogf("d3d11 CreateSwapChain err=%v", err)
			if err != nil {
				d3d11.IUnknownRelease(unsafe.Pointer(ctx), ctx.Vtbl.Release)
				d3d11.IUnknownRelease(unsafe.Pointer(dev), dev.Vtbl.Release)
				return nil, err
			}
			return &d3d11Context{win: w, dev: dev, ctx: ctx, swchain: swchain, syncInterval: diagPresentSyncInterval()}, nil
		},
	})
}

func (c *d3d11Context) API() gpu.API {
	return gpu.Direct3D11{Device: unsafe.Pointer(c.dev)}
}

func (c *d3d11Context) RenderTarget() (gpu.RenderTarget, error) {
	return gpu.Direct3D11RenderTarget{
		RenderTarget: unsafe.Pointer(c.renderTarget),
	}, nil
}

func (c *d3d11Context) Present() error {
	// FlashKit diag (Patch 2): log the first few Presents and then
	// every 100th, with duration. A Present that never returns (vblank
	// wait under DXVK/Vulkan) or one that always returns
	// DXGI_STATUS_OCCLUDED (0x087a0001) is the signature of a
	// black-but-alive window.
	start := time.Now()
	err := wrapErr(c.swchain.Present(c.syncInterval, 0))
	c.presents++
	if c.presents <= 5 || c.presents%100 == 0 {
		diagLogf("d3d11 Present #%d sync=%d err=%v took=%s", c.presents, c.syncInterval, err, time.Since(start))
	}
	return err
}

func wrapErr(err error) error {
	if err, ok := err.(d3d11.ErrorCode); ok {
		switch err.Code {
		case d3d11.DXGI_STATUS_OCCLUDED:
			// Ignore
			return nil
		case d3d11.DXGI_ERROR_DEVICE_RESET, d3d11.DXGI_ERROR_DEVICE_REMOVED, d3d11.D3DDDIERR_DEVICEREMOVED:
			return gpu.ErrDeviceLost
		}
	}
	return err
}

func (c *d3d11Context) Refresh() error {
	var width, height int
	_, width, height = c.win.HWND()
	if c.renderTarget != nil && width == c.width && height == c.height {
		return nil
	}
	c.releaseFBO()
	if err := c.swchain.ResizeBuffers(0, 0, 0, d3d11.DXGI_FORMAT_UNKNOWN, 0); err != nil {
		diagLogf("d3d11 Refresh ResizeBuffers err=%v size=%dx%d", wrapErr(err), width, height)
		return wrapErr(err)
	}
	c.width = width
	c.height = height

	backBuffer, err := c.swchain.GetBuffer(0, &d3d11.IID_Texture2D)
	if err != nil {
		diagLogf("d3d11 Refresh GetBuffer err=%v", err)
		return err
	}
	texture := (*d3d11.Resource)(unsafe.Pointer(backBuffer))
	renderTarget, err := c.dev.CreateRenderTargetView(texture)
	d3d11.IUnknownRelease(unsafe.Pointer(backBuffer), backBuffer.Vtbl.Release)
	if err != nil {
		return err
	}
	c.renderTarget = renderTarget
	return nil
}

func (c *d3d11Context) Lock() error {
	c.ctx.OMSetRenderTargets(c.renderTarget, nil)
	return nil
}

func (c *d3d11Context) Unlock() {}

func (c *d3d11Context) Release() {
	c.releaseFBO()
	if c.swchain != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.swchain), c.swchain.Vtbl.Release)
	}
	if c.ctx != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.ctx), c.ctx.Vtbl.Release)
	}
	if c.dev != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.dev), c.dev.Vtbl.Release)
	}
	*c = d3d11Context{}
	if debugDirectX {
		d3d11.ReportLiveObjects()
	}
}

func (c *d3d11Context) releaseFBO() {
	if c.renderTarget != nil {
		d3d11.IUnknownRelease(unsafe.Pointer(c.renderTarget), c.renderTarget.Vtbl.Release)
		c.renderTarget = nil
	}
}
