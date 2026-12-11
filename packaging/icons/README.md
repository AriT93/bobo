# Icons

`internal/brand/bobo.svg` is the source. Regenerate the PNGs after changing it:

```sh
for w in 16 32 48 64 128 256 512; do
  rsvg-convert -w $w -o packaging/icons/bobo-$w.png internal/brand/bobo.svg
done
rsvg-convert -w 256 -o internal/brand/bobo-256.png internal/brand/bobo.svg
rsvg-convert -w 128 -o internal/brand/bobo-128.png internal/brand/bobo.svg
```
