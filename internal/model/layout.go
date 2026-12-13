package model

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type Viewport struct {
	Position
	Zoom float64 `json:"zoom"`
}

type Layout struct {
	NodePositions  map[string]Position `json:"nodePositions"`
	CollapsedNodes []string            `json:"collapsedNodes"`
	Viewport       Viewport            `json:"viewport"`
}
