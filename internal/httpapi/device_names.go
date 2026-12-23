package httpapi

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

var identifierRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

var adjectives = []string{
	"swift", "calm", "bold", "quiet", "bright", "frosty", "silent", "amber",
	"gentle", "brave", "clever", "nimble", "vibrant", "cosmic", "solar", "lunar",
	"azure", "golden", "shadow", "spark", "radiant", "stellar", "noble", "serene",
}

var nouns = []string{
	"falcon", "panda", "tiger", "river", "cedar", "ocean", "harbor", "orbit",
	"beacon", "comet", "peak", "sparrow", "phoenix", "canyon", "aurora", "breeze",
	"summit", "drift", "meadow", "cascade", "haven", "horizon", "timber", "wave",
}

func generateFriendlyDeviceName(platform string) (name string, identifier string) {
	adj := randomChoice(adjectives)
	noun := randomChoice(nouns)

	prefix := "device"
	platformLabel := "Device"
	switch strings.ToLower(platform) {
	case "ios_pwa":
		prefix = "iphone"
		platformLabel = "iPhone"
	case "android_pwa", "android":
		prefix = "android"
		platformLabel = "Android"
	case "ios":
		prefix = "iphone"
		platformLabel = "iPhone"
	case "desktop_pwa":
		prefix = "desktop"
		platformLabel = "Desktop"
	case "web":
		prefix = "browser"
		platformLabel = "Browser"
	}

	identifier = fmt.Sprintf("%s-%s-%s", prefix, adj, noun)
	name = fmt.Sprintf("%s · %s-%s", platformLabel, adj, noun)
	return name, identifier
}

func randomChoice(list []string) string {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(list))))
	if err != nil {
		return list[0]
	}
	return list[n.Int64()]
}
