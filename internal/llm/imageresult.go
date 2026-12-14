package llm

import "strings"

// imageResultPrefix marks a tool result that carries an image (pi parity:
// read on a picture shows it to a vision model). Tools return plain strings,
// so the image travels encoded and the agent loop decodes it into
// Message.Images before the result is recorded or sent.
const imageResultPrefix = "\x00gif-image\x00"

// EncodeImageResult packs an image and a short text note into a tool result.
func EncodeImageResult(note string, img Image) string {
	return imageResultPrefix + img.MediaType + "\x00" + note + "\x00" + img.DataB64
}

// DecodeImageResult unpacks EncodeImageResult output; ok is false for an
// ordinary text result.
func DecodeImageResult(s string) (note string, img Image, ok bool) {
	rest, found := strings.CutPrefix(s, imageResultPrefix)
	if !found {
		return "", Image{}, false
	}
	parts := strings.SplitN(rest, "\x00", 3)
	if len(parts) != 3 {
		return "", Image{}, false
	}
	return parts[1], Image{MediaType: parts[0], DataB64: parts[2]}, true
}
