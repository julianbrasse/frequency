package feeds

// DefaultConnectors returns the registered V1 Milestone 1 feed connectors.
// Adding a new data source is a 1-file PR implementing FeedConnector + registering it here.
func DefaultConnectors() []FeedConnector {
	return []FeedConnector{
		AlertswissConnector{},
		BAFUHydroConnector{},
		SwissTransitConnector{},
		NinaDEConnector{},
		USGSQuakesConnector{},
		DigitalGridConnector{},
	}
}
