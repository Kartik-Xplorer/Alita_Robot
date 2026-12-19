package modules

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strings"
	"sync"
)

//go:embed assets/words.txt.gz
var compressedWordsGZ []byte

// sealWordTargets holds curated 5-letter target words for /sealword (ocean + common English).
var sealWordTargets = []string{
	"whale", "coral", "tides", "shark", "shell", "ocean", "pearl", "waves",
	"boats", "fleet", "squid", "crabs", "seals", "sails", "shore", "coast",
	"depth", "drift", "float", "surge", "storm", "brine", "coves", "docks",
	"water", "river", "creek", "beach", "sandy", "yacht", "buoys", "kelps",
	"otter", "trout", "perch", "bream", "fluke", "gulls", "spray", "swell",
	"about", "above", "actor", "acute", "admit", "adopt", "adult", "after",
	"again", "agent", "agree", "ahead", "alarm", "album", "alert", "alike",
	"alive", "allow", "alone", "along", "alter", "among", "anger", "angle",
	"angry", "apart", "apple", "apply", "arena", "argue", "arise", "array",
	"aside", "asset", "audio", "audit", "avoid", "award", "aware", "badly",
	"baker", "bases", "basic", "basis", "began", "begin", "begun", "being",
	"below", "bench", "birth", "black", "blame", "blind", "block", "blood",
	"board", "boost", "booth", "bound", "brain", "brand", "bread", "break",
	"breed", "brief", "bring", "broad", "broke", "brown", "build", "built",
	"buyer", "cable", "carry", "catch", "cause", "chain", "chair", "chart",
	"chase", "cheap", "check", "chest", "chief", "child", "chose", "civil",
	"claim", "class", "clean", "clear", "click", "clock", "close", "coach",
	"could", "count", "court", "cover", "craft", "crash", "cream", "crime",
	"cross", "crowd", "crown", "curve", "cycle", "daily", "dance", "dealt",
	"death", "debut", "delay", "dense", "doing", "doubt", "dozen", "draft",
	"drama", "drawn", "dream", "dress", "drink", "drive", "drove", "eager",
	"early", "earth", "eight", "elite", "empty", "enemy", "enjoy", "enter",
	"entry", "equal", "error", "event", "every", "exact", "exist", "extra",
	"faith", "false", "fault", "fiber", "field", "fifth", "fifty", "fight",
	"final", "first", "fixed", "flash", "floor", "fluid", "focus", "force",
	"forth", "forty", "forum", "found", "frame", "frank", "fraud", "fresh",
	"front", "fruit", "fully", "funny", "giant", "given", "glass", "globe",
	"going", "grace", "grade", "grand", "grant", "grass", "great", "green",
	"gross", "group", "grown", "guard", "guess", "guest", "guide", "happy",
	"heart", "heavy", "hence", "horse", "hotel", "house", "human", "ideal",
	"image", "index", "inner", "input", "issue", "joint", "judge", "known",
	"label", "large", "laser", "later", "laugh", "layer", "learn", "lease",
	"least", "leave", "legal", "level", "light", "limit", "links", "lives",
	"local", "logic", "loose", "lower", "lucky", "lunch", "magic", "major",
	"maker", "march", "match", "maybe", "mayor", "meant", "media", "metal",
	"might", "minor", "minus", "mixed", "model", "money", "month", "moral",
	"motor", "mount", "mouse", "mouth", "movie", "music", "needs", "never",
	"newly", "night", "noise", "north", "noted", "novel", "nurse", "occur",
	"offer", "often", "order", "other", "ought", "paint", "panel", "paper",
	"party", "peace", "phase", "phone", "photo", "piece", "pilot", "pitch",
	"place", "plain", "plane", "plant", "plate", "point", "pound", "power",
	"press", "price", "pride", "prime", "print", "prior", "prize", "proof",
	"proud", "prove", "queen", "quick", "quiet", "quite", "radio", "raise",
	"range", "rapid", "ratio", "reach", "react", "ready", "refer", "right",
	"rival", "rough", "round", "route", "royal", "rural", "scale", "scene",
	"scope", "score", "sense", "serve", "seven", "shall", "shape", "share",
	"sharp", "sheet", "shelf", "shift", "shine", "shirt", "shock", "shoot",
	"short", "shown", "sight", "since", "sixth", "sixty", "sized", "skill",
	"sleep", "slide", "small", "smart", "smile", "smoke", "solid", "solve",
	"sorry", "sound", "south", "space", "spare", "speak", "speed", "spend",
	"spent", "split", "spoke", "sport", "staff", "stage", "stake", "stand",
	"start", "state", "steam", "steel", "stick", "still", "stock", "stone",
	"stood", "store", "story", "strip", "stuck", "study", "stuff", "style",
	"sugar", "suite", "super", "sweet", "table", "taken", "taste", "taxes",
	"teach", "teeth", "thank", "theft", "their", "theme", "there", "these",
	"thick", "thing", "think", "third", "those", "three", "threw", "throw",
	"tight", "times", "tired", "title", "today", "topic", "total", "touch",
	"tough", "tower", "track", "trade", "train", "treat", "trend", "trial",
	"tried", "tries", "truck", "truly", "trust", "truth", "twice", "under",
	"undue", "union", "unity", "until", "upper", "upset", "urban", "usage",
	"usual", "valid", "value", "video", "virus", "visit", "vital", "voice",
	"waste", "watch", "wheel", "where", "which", "while", "white", "whole",
	"whose", "woman", "women", "world", "worry", "worse", "worst", "worth",
	"would", "wound", "write", "wrong", "wrote", "yield", "young", "youth",
}

// sealWordTargets4 holds curated 4-letter target words for /sealword 4.
var sealWordTargets4 = []string{
	"seal", "wave", "tide", "reef", "crab", "fish", "boat", "sail",
	"ship", "dock", "port", "cove", "gulf", "kelp", "buoy", "helm",
	"hull", "mast", "deck", "surf", "swim", "dive", "sand", "salt",
	"clam", "orca", "pike", "bass", "tuna", "carp", "gull", "tern",
	"foam", "mist", "wind", "gale", "calm", "deep", "blue", "aqua",
	"crew", "mate", "knot", "rope", "star", "moon", "land", "back",
	"last", "love", "life", "hope", "time", "fast", "flow", "glow",
	"cool", "warm", "pure", "true", "safe", "home", "play", "game",
	"word", "mind", "luck", "gold", "jade", "ruby", "lake", "pond",
}

// sealWordTargets6 holds curated 6-letter target words for /sealword 6.
var sealWordTargets6 = []string{
	"anchor", "harbor", "island", "lagoon", "marina", "marine", "oceans", "paddle",
	"pirate", "sailor", "salmon", "shrimp", "splash", "stream", "vessel", "voyage",
	"walrus", "whales", "turtle", "sponge", "prawns", "oyster", "mussel", "kraken",
	"beacon", "breeze", "bridge", "canyon", "castle", "circle", "clouds", "course",
	"cruise", "dragon", "energy", "escape", "falcon", "forest", "friend", "future",
	"galaxy", "garden", "gentle", "golden", "hunter", "impact", "jacket", "jungle",
	"knight", "launch", "legend", "lights", "market", "master", "memory", "meteor",
	"mirror", "moment", "motion", "native", "nature", "nectar", "orange", "oxygen",
	"palace", "planet", "player", "pocket", "portal", "profit", "puzzle", "quartz",
	"radius", "rescue", "reward", "rhythm", "rocket", "runner", "safety", "school",
	"screen", "search", "season", "secret", "shadow", "shield", "signal", "silver",
	"simple", "spirit", "spring", "square", "stable", "statue", "status", "storms",
	"strand", "strong", "summer", "sunset", "supply", "switch", "symbol", "system",
	"talent", "target", "temple", "throne", "ticket", "timber", "travel", "unique",
	"valley", "vision", "wealth", "weapon", "winter", "wisdom", "wonder", "zenith",
}

// sealWordTargets7 holds curated 7-letter target words for /sealword 7.
var sealWordTargets7 = []string{
	"dolphin", "lobster", "octopus", "penguin", "seagull", "seaweed", "compass", "captain",
	"cruiser", "current", "harpoon", "iceberg", "mermaid", "monsoon", "pelican", "sailing",
	"shallow", "seaside", "snorkel", "surface", "tsunami", "typhoon", "abyssal", "anchors",
	"aquatic", "coastal", "estuary", "fishing", "harbors", "islands", "lagoons", "mariner",
	"narrows", "oysters", "pirates", "sailors", "sandbar", "seabird", "seafood", "seawall",
	"surfing", "trawler", "voyager", "whaling", "amazing", "balance", "battery", "blanket",
	"bravery", "brother", "builder", "capture", "chapter", "charity", "climate", "comfort",
	"courage", "crystal", "curious", "diamond", "digital", "dynamic", "eclipse", "element",
	"emerald", "evening", "explore", "fantasy", "feather", "fortune", "freedom", "gallery",
	"gateway", "glacier", "gravity", "harmony", "horizon", "journey", "justice", "kingdom",
	"lantern", "liberty", "machine", "miracle", "mission", "mystery", "natural", "network",
	"package", "partner", "passage", "pattern", "perfect", "phoenix", "pioneer", "popular",
	"promise", "protect", "rainbow", "resolve", "shelter",
}

func pickSealWordTarget(length int, randIntN func(int) int) string {
	var list []string
	switch length {
	case 4:
		list = sealWordTargets4
	case 6:
		list = sealWordTargets6
	case 7:
		list = sealWordTargets7
	default:
		list = sealWordTargets
	}
	return list[randIntN(len(list))]
}

var (
	validWordsOnce sync.Once
	validWordsMap  map[string]struct{}
)

func getValidWordsMap() map[string]struct{} {
	validWordsOnce.Do(func() {
		m := make(map[string]struct{}, 175000)
		for _, list := range [][]string{sealWordTargets4, sealWordTargets, sealWordTargets6, sealWordTargets7} {
			for _, w := range list {
				m[w] = struct{}{}
			}
		}
		if gr, err := gzip.NewReader(bytes.NewReader(compressedWordsGZ)); err == nil {
			scanner := bufio.NewScanner(gr)
			for scanner.Scan() {
				w := strings.ToLower(strings.TrimSpace(scanner.Text()))
				if len(w) >= 3 {
					m[w] = struct{}{}
				}
			}
			_ = gr.Close()
		}
		validWordsMap = m
	})
	return validWordsMap
}

func isValidEnglishWord(word string) bool {
	w := strings.ToLower(strings.TrimSpace(word))
	if len(w) < 3 {
		return false
	}
	for i := 0; i < len(w); i++ {
		if w[i] < 'a' || w[i] > 'z' {
			return false
		}
	}
	_, ok := getValidWordsMap()[w]
	return ok
}
