package stations

import "github.com/Diffora-dev/diffora/internal/stationfile/stations"

type (
	Result  = stations.Result
	Problem = stations.Problem
	Level   = stations.Level
)

const (
	Error   = stations.Error
	Warning = stations.Warning
)

func Check(src string, files []string) Result { return stations.Check(src, files) }
