package pdf

import (
	_ "embed"

	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/core/entity"
	"github.com/johnfercher/maroto/v2/pkg/props"
	"github.com/johnfercher/maroto/v2/pkg/repository"
)

const fontFamilyNewsreader = "newsreader"

// LegalX palette colors for Newsreader serif hierarchy (navy / near-black only).
var (
	colorNearBlack = props.Color{Red: 13, Green: 17, Blue: 23}
	colorNavy      = props.Color{Red: 26, Green: 58, Blue: 92}
)

//go:embed fonts/Newsreader-Medium.ttf
var newsreaderMediumTTF []byte

//go:embed fonts/Newsreader-SemiBold.ttf
var newsreaderSemiBoldTTF []byte

//go:embed fonts/OFL.txt
var newsreaderLicenseOFL string

var loadNewsreaderFonts = func() ([]*entity.CustomFont, error) {
	return repository.New().
		AddUTF8FontFromBytes(fontFamilyNewsreader, fontstyle.Normal, newsreaderMediumTTF).
		AddUTF8FontFromBytes(fontFamilyNewsreader, fontstyle.Bold, newsreaderSemiBoldTTF).
		Load()
}
