package routing

// TestTraffic is hand-written foot traffic that stands in for the class-schedule model, so
// the weight pipeline can be checked end to end before real data exists.
var TestTraffic = TrafficConfig{
	Waves: []Wave{{
		Name:        "Brown Hall 12:50 class change",
		Building:    "Brown Hall", // its entrances are tagged in the graph editor
		Start:       Clock(12, 50),
		Pedestrians: 100,
	}},
	Turns:            EqualTurns{},
	CrowdThreshold:   10,      // pedestrians on one edge before robots slow down
	CrowdSpeedFactor: 1.0 / 3, // crowded edges hold robots to a third of cruising speed
}
