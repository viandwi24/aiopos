package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"unicode"
)

// Demo pictures are generated, never stored in the repository: a solid colour with the first letter
// of the name. They are valid PNGs, so the files service accepts them like any upload.

// font5x7 holds the letters of the alphabet as 7 rows of 5 columns ("#" is ink).
var font5x7 = map[rune][7]string{
	'A': {".###.", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
	'C': {".###.", "#...#", "#....", "#....", "#....", "#...#", ".###."},
	'D': {"####.", "#...#", "#...#", "#...#", "#...#", "#...#", "####."},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'F': {"#####", "#....", "#....", "####.", "#....", "#....", "#...."},
	'G': {".###.", "#...#", "#....", "#.###", "#...#", "#...#", ".###."},
	'H': {"#...#", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'I': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "#####"},
	'J': {"..###", "...#.", "...#.", "...#.", "...#.", "#..#.", ".##.."},
	'K': {"#...#", "#..#.", "#.#..", "##...", "#.#..", "#..#.", "#...#"},
	'L': {"#....", "#....", "#....", "#....", "#....", "#....", "#####"},
	'M': {"#...#", "##.##", "#.#.#", "#.#.#", "#...#", "#...#", "#...#"},
	'N': {"#...#", "##..#", "#.#.#", "#..##", "#...#", "#...#", "#...#"},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'Q': {".###.", "#...#", "#...#", "#...#", "#.#.#", "#..#.", ".##.#"},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'S': {".####", "#....", "#....", ".###.", "....#", "....#", "####."},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'V': {"#...#", "#...#", "#...#", "#...#", "#...#", ".#.#.", "..#.."},
	'W': {"#...#", "#...#", "#...#", "#.#.#", "#.#.#", "##.##", "#...#"},
	'X': {"#...#", "#...#", ".#.#.", "..#..", ".#.#.", "#...#", "#...#"},
	'Y': {"#...#", "#...#", ".#.#.", "..#..", "..#..", "..#..", "..#.."},
	'Z': {"#####", "....#", "...#.", "..#..", ".#...", "#....", "#####"},
}

// demoPNG is a size x size picture of one colour with the initial of name drawn in white.
func demoPNG(size int, bg color.RGBA, name string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	var initial rune = 'A'
	for _, r := range name {
		if unicode.IsLetter(r) {
			initial = unicode.ToUpper(r)
			break
		}
	}
	glyph, ok := font5x7[initial]
	if !ok {
		glyph = font5x7['A']
	}
	cell := size / 10 // the glyph is 5 cells wide and 7 tall, centred
	x0, y0 := (size-5*cell)/2, (size-7*cell)/2
	white := color.RGBA{255, 255, 255, 255}
	for row, line := range glyph {
		for col, c := range line {
			if c != '#' {
				continue
			}
			for dy := 0; dy < cell; dy++ {
				for dx := 0; dx < cell; dx++ {
					img.SetRGBA(x0+col*cell+dx, y0+row*cell+dy, white)
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err) // encoding an in-memory image cannot fail
	}
	return buf.Bytes()
}

// palette gives each demo item a stable colour from its position.
var palette = []color.RGBA{
	{139, 94, 60, 255}, {196, 120, 40, 255}, {90, 130, 80, 255}, {70, 110, 160, 255},
	{150, 80, 110, 255}, {100, 100, 120, 255}, {180, 70, 60, 255}, {60, 140, 140, 255},
}
