package keymap

//go:generate go run ./cmd/keysdoc -root ../..
//go:generate sh -c "if command -v makeinfo >/dev/null 2>&1; then makeinfo --no-split -o ../../man/bobo.info ../../man/bobo.texi && makeinfo --no-split --plaintext -o ../../man/bobo.txt ../../man/bobo.texi && (cd ../../man && shasum -a 256 bobo.texi keys.texi > bobo.info.sum); else echo 'makeinfo not found; leaving committed Info files unchanged'; fi"
