# Diskseer artwork

![Diskseer logo](../assets/diskseer.png)

The white disk and orange read head identify the app, the report and the executable. The source is a 512 × 512 PNG. The dashboard embeds a 64 px PNG as its logo and favicon. The Windows icon includes 16, 24, 32, 48, 64, 128 and 256 px representations.

## Rebuild the resources

On Windows with Go and PowerShell, run these commands from the repository root.

```powershell
pwsh -NoProfile -File tools/make-icon.ps1
foreach ($arch in 'amd64','386','arm64') {
    go run tools/makesyso.go assets/diskseer.ico "rsrc_windows_$arch.syso"
    if ($LASTEXITCODE -ne 0) { throw 'Resource build failed' }
}
```

The generated COFF files are checked in so normal builds use the appropriate icon without requiring an image tool. The resource generator sets the machine and address relocation for each Windows target. To import a new square master, pass `-Source path/to/master.png` to the PowerShell script once, then rerun the Go step.

## Origin

The first version of this mark was generated with built-in ImageGen using a transparent background. Windows image tooling encoded the smaller sizes. The original generation prompt follows for reproducibility. A repeated generation may produce different pixels.

> Use case: logo-brand. Design a single original, production-ready application icon mark for Diskseer, a Windows storage diagnostics utility. One strong, very simple symbol, readable at 24px: on a nearly full-bleed dark ink teal (#102D30) rounded square tile, a bold clean off-white disk platter with a circular dark central hub, with a bright orange (#FF612D) tapered read-head arm coming diagonally up from the lower right toward the hub. Make the disc and the precision pointer form a subtle watchful eye. Crisp geometric silhouette, generous spacing, perfectly balanced at center, flat pure colors and high contrast, no shadows, no gradients, no texture, no lettering or type, no extra marks. Square 1:1, flat orthographic front view. One tile fills 94 percent of image width with identical 3 percent transparent margins around all sides. Genuine transparency outside the rounded tile.
