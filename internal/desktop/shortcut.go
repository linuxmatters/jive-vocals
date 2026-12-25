package desktop

import (
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// letterKey finds the key that types a letter in the current keyboard layout.
// The letter is given as its key on a United States keyboard, because Ebitengine
// names a key by that position. A layout without Latin letters, such as Greek,
// keeps the position.
func letterKey(letter ebiten.Key, name func(ebiten.Key) string) ebiten.Key {
	types := func(k ebiten.Key) bool { return strings.EqualFold(name(k), letter.String()) }
	if types(letter) {
		return letter
	}
	for k := ebiten.Key(0); k <= ebiten.KeyMax; k++ {
		if types(k) {
			return k
		}
	}
	return letter
}

func letterPressed(letter ebiten.Key) bool {
	return len(inpututil.AppendJustPressedKeys(nil)) > 0 &&
		inpututil.IsKeyJustPressed(letterKey(letter, ebiten.KeyName))
}
