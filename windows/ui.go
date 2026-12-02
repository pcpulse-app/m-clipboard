package main

import (
	"bytes"
	_ "image/png"
	_ "embed"
	"fmt"
	"image"
	"math"
	"image/color"
	"os"
	"sort"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

//go:embed icon-256.png
var iconPNG []byte

var iconOp paint.ImageOp

func init() {
	if im, _, err := image.Decode(bytes.NewReader(iconPNG)); err == nil {
		iconOp = paint.NewImageOp(im)
	}
}

//go:embed Amiri-Regular.ttf
var amiriTTF []byte

var (
	colBG   = color.NRGBA{0, 0, 0, 255}
	colCard = color.NRGBA{20, 20, 20, 255}
	colRed  = color.NRGBA{230, 57, 70, 255}
	colDim  = color.NRGBA{154, 154, 154, 255}
	colTxt  = color.NRGBA{242, 242, 242, 255}
	colGrn  = color.NRGBA{57, 211, 83, 255}
)

type histBtn struct {
	id  string
	btn widget.Clickable
}

func fill(gtx layout.Context, c color.NRGBA) {
	paint.Fill(gtx.Ops, c)
}

func card(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		m := op.Record(gtx.Ops)
		dims := layout.UniformInset(unit.Dp(10)).Layout(gtx, w)
		call := m.Stop()
		rr := gtx.Dp(10)
		st := clip.UniformRRect(
			image.Rect(0, 0, dims.Size.X, dims.Size.Y), rr).Push(gtx.Ops)
		paint.Fill(gtx.Ops, colCard)
		st.Pop()
		call.Add(gtx.Ops)
		return dims
	})
}


func strokePts(ops *op.Ops, w float32, c color.NRGBA, pts ...f32.Point) {
	var p clip.Path
	p.Begin(ops)
	p.MoveTo(pts[0])
	for _, q := range pts[1:] {
		p.LineTo(q)
	}
	st := clip.Stroke{Path: p.End(), Width: w}.Op().Push(ops)
	paint.Fill(ops, c)
	st.Pop()
}

var btnAnim = map[*widget.Clickable]float32{}

func animColor(gtx layout.Context, b *widget.Clickable) color.NRGBA {
	var target float32
	if b.Hovered() {
		target = 1
	}
	if b.Pressed() {
		target = 2
	}
	a := btnAnim[b]
	a += (target - a) * 0.3
	if math.Abs(float64(target-a)) > 0.01 {
		gtx.Execute(op.InvalidateCmd{})
	} else {
		a = target
	}
	btnAnim[b] = a
	base := colRed
	hov := color.NRGBA{248, 92, 103, 255}
	press := color.NRGBA{180, 36, 48, 255}
	if a <= 1 {
		return lerp(base, hov, a)
	}
	return lerp(hov, press, a-1)
}

func pillBtn(gtx layout.Context, th *material.Theme, b *widget.Clickable, label string) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		m := op.Record(gtx.Ops)
		dims := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(th, label)
			l.Color = color.NRGBA{255, 255, 255, 255}
			return l.Layout(gtx)
		})
		call := m.Stop()
		rr := clip.UniformRRect(image.Rect(0, 0, dims.Size.X, dims.Size.Y), dims.Size.Y/2).Push(gtx.Ops)
		paint.Fill(gtx.Ops, animColor(gtx, b))
		rr.Pop()
		call.Add(gtx.Ops)
		return dims
	})
}

func iconBtn(gtx layout.Context, b *widget.Clickable, bg color.NRGBA, draw func(size float32)) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		if bg.A == 0 {
			bg = animColor(gtx, b)
		}
		size := gtx.Dp(36)
		rr := clip.UniformRRect(image.Rect(0, 0, size, size), size/2).Push(gtx.Ops)
		paint.Fill(gtx.Ops, bg)
		rr.Pop()
		draw(float32(size))
		return layout.Dimensions{Size: image.Pt(size, size)}
	})
}

func drawX(ops *op.Ops, size float32, c color.NRGBA) {
	m := size * 0.32
	strokePts(ops, size*0.08, c, f32.Pt(m, m), f32.Pt(size-m, size-m))
	strokePts(ops, size*0.08, c, f32.Pt(size-m, m), f32.Pt(m, size-m))
}

func drawCopy(ops *op.Ops, size float32, c color.NRGBA) {
	u := size / 36
	w := 2 * u
	r1 := clip.UniformRRect(image.Rect(int(13*u), int(8*u), int(26*u), int(24*u)), int(3*u))
	st := clip.Stroke{Path: r1.Path(ops), Width: w}.Op().Push(ops)
	paint.Fill(ops, c)
	st.Pop()
	strokePts(ops, w, c, f32.Pt(10*u, 12*u), f32.Pt(10*u, 28*u), f32.Pt(21*u, 28*u))
}

func drawCheck(ops *op.Ops, size float32, c color.NRGBA, k float32) {
	u := size / 36 * k
	o := size / 2
	strokePts(ops, 3*size/36, c,
		f32.Pt(o-8*u, o+0*u), f32.Pt(o-2*u, o+6*u), f32.Pt(o+9*u, o-6*u))
}

func lerp(a, b color.NRGBA, t float32) color.NRGBA {
	f := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t) }
	return color.NRGBA{f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255}
}

var _ = math.Pi

func runUI() {
	go func() {
		w := new(app.Window)
		w.Option(app.Title("M Clipboard"), app.Size(unit.Dp(460), unit.Dp(720)), app.MinSize(unit.Dp(360), unit.Dp(480)))
		face, err := opentype.Parse(amiriTTF)
		if err != nil {
			logf("font: %v", err)
			os.Exit(1)
		}
		th := material.NewTheme()
		coll := append([]font.FontFace{}, gofont.Regular()...)
		coll = append(coll, font.FontFace{Font: font.Font{Typeface: "Amiri"}, Face: face})
		th.Shaper = text.NewShaper(text.WithCollection(coll))
		th.Palette.Bg = colBG
		th.Palette.Fg = colTxt
		th.Palette.ContrastBg = colRed
		th.Palette.ContrastFg = color.NRGBA{255, 255, 255, 255}

		var ops op.Ops
		var editor widget.Editor
		editor.Submit = false
		var sendBtn, pasteBtn, clearBtn, updBtn, applyBtn widget.Clickable
		var list widget.List
		list.Axis = layout.Vertical
		trustBtns := map[string]*widget.Clickable{}
		histBtns := map[string]*widget.Clickable{}
		delBtns := map[string]*widget.Clickable{}
		copiedAt := map[string]time.Time{}
		status := ""
		statusAt := time.Time{}
		setStatus := func(s string) { status = s; statusAt = time.Now() }

		checkUpdateAsync()
		go func() {
			for range time.Tick(6 * time.Hour) {
				checkUpdateAsync()
			}
		}()
		go func() {
			for range time.Tick(1500 * time.Millisecond) {
				w.Invalidate()
			}
		}()
		go func() {
			for range showCh {
				w.Invalidate()
			}
		}()

		for {
			switch e := w.Event().(type) {
			case app.DestroyEvent:
				os.Exit(0)
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				fill(gtx, colBG)

				if sendBtn.Clicked(gtx) {
					t := editor.Text()
					if t != "" {
						lastSetText = t
						lastSetAt = time.Now()
						setClipboardText(t)
						broadcastClip(t)
						editor.SetText("")
						setStatus("Sent ✓")
					}
				}
				if pasteBtn.Clicked(gtx) {
					editor.SetText(getClipboardText())
				}
				if clearBtn.Clicked(gtx) {
					mu.Lock()
					cfg.History = []Clip{}
					mu.Unlock()
					saveConfig()
				}
				if applyBtn.Clicked(gtx) {
					applyUpdateAsync()
				}
				if updBtn.Clicked(gtx) {
					checkUpdateAsync()
				}

				mu.Lock()
				ps := make([]Peer, 0, len(peers))
				best := map[string]*Peer{}
				anyTrusted := map[string]bool{}
				for _, p := range peers {
					k := p.Kind + "|" + p.Name
					if p.Trusted {
						anyTrusted[k] = true
					}
					if b := best[k]; b == nil || p.LastSeen > b.LastSeen {
						best[k] = p
					}
				}
				for k, p := range best {
					q := *p
					q.Trusted = anyTrusted[k]
					ps = append(ps, q)
				}
				sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
				hist := make([]Clip, len(cfg.History))
				copy(hist, cfg.History)
				devName := cfg.Name
				mu.Unlock()

				for _, p := range ps {
					b := trustBtns[p.ID]
					if b == nil {
						b = new(widget.Clickable)
						trustBtns[p.ID] = b
					}
					d := delBtns[p.ID]
					if d == nil {
						d = new(widget.Clickable)
						delBtns[p.ID] = d
					}
					if d.Clicked(gtx) {
						mu.Lock()
						for id, pp := range peers {
							if pp.Kind == p.Kind && pp.Name == p.Name {
								delete(cfg.Trusted, id)
								delete(peers, id)
							}
						}
						delete(cfg.Trusted, p.ID)
						mu.Unlock()
						saveConfig()
					}
					if b.Clicked(gtx) {
						mu.Lock()
						cfg.Trusted[p.ID] = p.Name
						if pp := peers[p.ID]; pp != nil {
							pp.Trusted = true
						}
						mu.Unlock()
						saveConfig()
					}
				}
				for _, c := range hist {
					b := histBtns[c.ID]
					if b == nil {
						b = new(widget.Clickable)
						histBtns[c.ID] = b
					}
					if b.Clicked(gtx) {
						lastSetText = c.Text
						lastSetAt = time.Now()
						setClipboardText(c.Text)
						copiedAt[c.ID] = time.Now()
						setStatus("Copied ✓")
					}
				}

				updateState.Lock()
				updMsg := ""
				updLatest := updateState.Latest
				applying := updateState.Applying
				if updateState.Err != "" {
					updMsg = updateState.Err
				} else if updateState.Checking {
					updMsg = "Checking..."
				} else if updateState.Done {
					if updateState.Latest == "" {
						updMsg = "Could not reach GitHub"
					} else if verNewer(updateState.Latest, Version) {
						updMsg = "Update available v" + updateState.Latest
					} else {
						updMsg = "You are up to date ✓"
					}
				}
				updateState.Unlock()
				hasUpd := updateAvailable()
				if status != "" && time.Since(statusAt) > 3*time.Second {
					status = ""
				}

				small := func(s string, c color.NRGBA) layout.Widget {
					return func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(th, s)
						l.Color = c
						return l.Layout(gtx)
					}
				}
				centered := func(t string, c color.NRGBA) layout.Widget {
					return func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(th, t)
						l.Color = c
						l.Alignment = text.Middle
						return l.Layout(gtx)
					}
				}
				redBtn := func(b *widget.Clickable, t string) layout.Widget {
					return func(gtx layout.Context) layout.Dimensions { return pillBtn(gtx, th, b, t) }
				}
				ghostBtn := redBtn
				items := []layout.Widget{}
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								sz := gtx.Dp(72)
								gtx.Constraints = layout.Exact(image.Pt(sz, sz))
								return widget.Image{Src: iconOp, Fit: widget.Contain}.Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								t := material.H6(th, "M Clipboard")
								t.Color = colRed
								t.Alignment = text.Middle
								return t.Layout(gtx)
							}),
						)
						})
					})
				})
				if hasUpd {
					items = append(items, func(gtx layout.Context) layout.Dimensions {
						return card(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, small("New version v"+updLatest, colTxt)),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if applying {
										return small("Downloading and installing...", colGrn)(gtx)
									}
									return pillBtn(gtx, th, &applyBtn, "Update Now")
								}),
							)
						})
					})
				}
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return card(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								ed := material.Editor(th, &editor, "Type or paste here...")
								ed.HintColor = colDim
								gtx.Constraints.Min.Y = gtx.Dp(60)
								return ed.Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
									layout.Rigid(ghostBtn(&pasteBtn, "Paste")),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Rigid(redBtn(&sendBtn, "Send to devices")),
								)
							}),
						)
					})
				})
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return material.Subtitle1(th, "Devices on network").Layout(gtx)
					})
				})
				if len(ps) == 0 {
					items = append(items, func(gtx layout.Context) layout.Dimensions {
						return card(gtx, small("No other devices found yet", colDim))
					})
				}
				for _, p := range ps {
					p := p
					items = append(items, func(gtx layout.Context) layout.Dimensions {
						return card(gtx, func(gtx layout.Context) layout.Dimensions {
							kind := "Computer"
							if p.Kind == "phone" {
								kind = "Phone"
							}
							st := "Offline"
							dc := colDim
							if p.Online {
								st = "Online"
								dc = colGrn
							}
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(material.Body1(th, p.Name).Layout),
										layout.Rigid(small(kind+" · "+st, dc)),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if p.Trusted {
										return small("Trusted", colGrn)(gtx)
									}
									return redBtn(trustBtns[p.ID], "Trust")(gtx)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return iconBtn(gtx, delBtns[p.ID], color.NRGBA{}, func(sz float32) {
										drawX(gtx.Ops, sz, color.NRGBA{255, 255, 255, 255})
									})
								}),
							)
						})
					})
				}
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, material.Subtitle1(th, "History").Layout),
							layout.Rigid(ghostBtn(&clearBtn, "Clear")),
						)
					})
				})
				if len(hist) == 0 {
					items = append(items, func(gtx layout.Context) layout.Dimensions {
						return card(gtx, small("Nothing copied yet", colDim))
					})
				}
				for _, c := range hist {
					c := c
					items = append(items, func(gtx layout.Context) layout.Dimensions {
						return card(gtx, func(gtx layout.Context) layout.Dimensions {
							t := c.Text
							r := []rune(t)
							if len(r) > 240 {
								t = string(r[:240]) + "…"
							}
							meta := fmt.Sprintf("From: %s · %s", c.From, time.UnixMilli(c.TS).Format("03:04 PM"))
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											l := material.Body1(th, t)
											l.MaxLines = 4
											return l.Layout(gtx)
										}),
										layout.Rigid(small(meta, colRed)),
									)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									bg := color.NRGBA{}
									anim := false
									var k float32
									if at, ok := copiedAt[c.ID]; ok {
										el := time.Since(at).Seconds()
										if el < 1.4 {
											anim = true
											tt := float32(el / 1.4)
											bg = lerp(colGrn, colRed, tt*tt)
											pop := float32(el / 0.25)
											if pop > 1 {
												pop = 1
											}
											k = 0.6 + 0.6*float32(math.Sin(float64(pop)*math.Pi/2*1.0)) + 0.0
											if pop >= 1 {
												k = 1.2 - 0.2*float32(math.Min(1, (el-0.25)/0.2))
											}
											gtx.Execute(op.InvalidateCmd{})
										}
									}
									return iconBtn(gtx, histBtns[c.ID], bg, func(sz float32) {
										if anim {
											drawCheck(gtx.Ops, sz, color.NRGBA{255, 255, 255, 255}, k)
										} else {
											drawCopy(gtx.Ops, sz, color.NRGBA{255, 255, 255, 255})
										}
									})
								}),
							)
						})
					})
				}
				items = append(items, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(small("Device name: "+devName, colDim)),
							layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
							layout.Rigid(ghostBtn(&updBtn, "Check for updates")),
							layout.Rigid(small(updMsg, colDim)),
							layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
							layout.Rigid(centered("Designed by Mohamed Ibrahim © 2027", colDim)),
							layout.Rigid(centered("Version "+Version, colDim)),
						)
					})
				})

				layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return material.List(th, &list).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
								return items[i](gtx)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if status == "" {
								return layout.Dimensions{}
							}
							return small(status, colGrn)(gtx)
						}),
					)
				})
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
}
