package format

import (
	"fmt"
	"time"
)

func Bytes(value int64) string {
	if value < 0 {
		value = 0
	}
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	divisor, exponent := int64(unit), 0
	for n := value / unit; n >= unit && exponent < 3; n /= unit {
		divisor *= unit
		exponent++
	}
	return fmt.Sprintf("%.1f %cB", float64(value)/float64(divisor), "KMGTPE"[exponent])
}

func Usage(upload, download, total int64) string {
	if total <= 0 {
		return "-"
	}
	return Bytes(upload+download) + "/" + Bytes(total)
}

func Expire(epoch int64) string {
	if epoch <= 0 {
		return "-"
	}
	return time.Unix(epoch, 0).Format("2006-01-02")
}
