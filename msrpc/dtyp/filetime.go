package dtyp

import (
	"encoding/binary"
	"encoding/json"
	"time"
)

func (ft *Filetime) MarshalJSON() ([]byte, error) {
	if ft.IsNever() {
		return json.Marshal("never")
	}
	return json.Marshal(ft.AsTime())
}

func (ft *Filetime) IsNever() bool {
	return ft.LowDateTime == 0xFFFFFFFF && ft.HighDateTime == 0x7FFFFFFF
}

func (ft *Filetime) IsZero() bool {
	return ft.LowDateTime == 0 && ft.HighDateTime == 0
}

// AsTime returns the UTC timestamp, or the zero time for a zero Filetime.
func (ft *Filetime) AsTime() time.Time {
	if ft.IsZero() {
		return time.Time{}
	}
	const ticksPerSecond = 10_000_000
	const unixEpoch = 116_444_736_000_000_000 // FILETIME ticks from 1601 to 1970
	ticks := (int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)) - unixEpoch
	return time.Unix(ticks/ticksPerSecond, (ticks%ticksPerSecond)*100).UTC()
}

func (ft *Filetime) DecodeBinary(b []byte) error {
	u := binary.LittleEndian.Uint64(b)
	ft.HighDateTime = uint32(u >> 32)
	ft.LowDateTime = uint32(u)
	return nil
}
