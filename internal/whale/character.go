package whale

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"mygo-pilot/internal/theme"
)

// Look is persistable presentation only. Empty fields retain the original whale
// and its inherited accent. A random choice is resolved once, then stored.
type Look struct{ Shape, Color string }
type ShapeChoice struct{ ID, Label string }

var Shapes = [...]ShapeChoice{
	{"whale", "鲸鱼"}, {"round", "圆团"}, {"cloud", "云朵"}, {"square", "方块"},
	{"star", "四角星"}, {"twin", "双瓣"}, {"heart", "爱心"}, {"flower", "花朵"},
	{"egg", "蛋形"}, {"bean", "豆子"}, {"triangle", "圆角三角"}, {"arch", "拱形"},
	{"plus", "十字"}, {"hex", "六边形"},
}

func NormalizeLook(look Look) (Look, bool) {
	look.Shape = strings.ToLower(strings.TrimSpace(look.Shape))
	if look.Shape == "" {
		look.Shape = "whale"
	}
	found := false
	for _, s := range Shapes {
		if look.Shape == s.ID {
			found = true
			break
		}
	}
	color, ok := theme.NormalizeCharacterColor(look.Color)
	if !found || !ok {
		return Look{}, false
	}
	look.Color = color
	return look, true
}

// RandomLook uses the existing UTF-16 FNV-1a seed mapping: repeated identities
// keep their appearance. The screenshot's 13 shapes form the random pool;
// whale remains an explicit choice. No randomness is consumed while drawing.
func RandomLook(seed string) Look {
	colors := [...]string{"red", "orange", "yellow", "green", "cyan", "blue", "violet", "magenta"}
	return Look{Shape: Shapes[1+int(hash(seed+":shape")%uint32(len(Shapes)-1))].ID, Color: colors[hash(seed+":color")%uint32(len(colors))]}
}

type character struct {
	body, belly, shade [][2]float32
	eyes               [][5]float64
	bounds, eyeBounds  ui.Rect
}

var whaleCharacter = &character{
	body: bodyPoints, belly: bellyPoints, shade: shadePoints, eyes: eyes,
	bounds:    ui.Rect{X: 4, Y: 20.9, W: 91.9, H: 58.1},
	eyeBounds: ui.Rect{X: 64.89446258544922, Y: 31.45920753479004, W: 28.109268188476562, H: 29.27240562438965},
}

func characterFor(shape string) *character {
	if c := referenceCharacters[shape]; c != nil {
		return c
	}
	return whaleCharacter
}
func newCharacter(body [][2]float32, eyes [][5]float64) *character {
	c := &character{body: body, eyes: eyes}
	x0, y0, x1, y1 := float32(100), float32(100), float32(0), float32(0)
	for _, v := range body {
		x0 = min(x0, v[0])
		y0 = min(y0, v[1])
		x1 = max(x1, v[0])
		y1 = max(y1, v[1])
	}
	c.bounds = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	x0, y0, x1, y1 = 100, 100, 0, 0
	for _, e := range eyes {
		sin, cos := math.Sincos(e[4] * math.Pi / 180)
		w, h := float32(math.Abs(cos)*e[2]+math.Abs(sin)*e[3]), float32(math.Abs(sin)*e[2]+math.Abs(cos)*e[3])
		x, y := float32(e[0]), float32(e[1])
		x0 = min(x0, x-w/2)
		y0 = min(y0, y-h/2)
		x1 = max(x1, x+w/2)
		y1 = max(y1, y+h/2)
	}
	c.eyeBounds = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	return c
}
