package clock

import "github.com/dromara/carbon/v2"

type Carbon struct{}

func New() Carbon { return Carbon{} }

func (Carbon) UnixMilli() int64 { return carbon.Now().TimestampMilli() }
