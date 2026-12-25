package parkingtypes

type Reading struct {
	Level string
	Place string
	Taken bool
}

type Closure struct {
	Level  string
	Closed bool
}

type Display struct {
	FreePlaces map[string]int
}
