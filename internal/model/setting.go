package model

const (
	KeyTempThresholdC    = "temp_threshold_c"
	KeyGasThreshold      = "gas_threshold"
	KeyWeightToleranceG  = "weight_tolerance_g"
	KeyAlertTempEnabled  = "alert_temp_enabled"
	KeyAlertGasEnabled   = "alert_gas_enabled"
	KeyAlertWeightDownOn = "alert_weight_down_enabled"
	KeyAlertWeightUpOn   = "alert_weight_up_enabled"
	KeyPeltierEnabled    = "peltier_enabled"
	KeyFanEnabled        = "fan_enabled"
)

type Settings struct {
	// Batas suhu (C): alert kalau suhu rata-rata di atas batas ini selama beberapa menit.
	TempThresholdC float64 `json:"temp_threshold_c"`
	// Ambang gas dalam nilai ADC mentah (ESP32-C3: 0-4095), bukan ppm.
	GasThreshold float64 `json:"gas_threshold"`

	// Toleransi berat (g): alert kalau berat berubah lebih dari ini dalam 1 menit
	// terakhir (dibandingkan dengan data sensor sebelumnya, tanpa acuan tersimpan).
	WeightToleranceG float64 `json:"weight_tolerance_g"`
	// Saklar tiap jenis alert.
	AlertTempEnabled       bool `json:"alert_temp_enabled"`
	AlertGasEnabled        bool `json:"alert_gas_enabled"`
	AlertWeightDownEnabled bool `json:"alert_weight_down_enabled"` // berat berkurang
	AlertWeightUpEnabled   bool `json:"alert_weight_up_enabled"`   // berat bertambah

	PeltierEnabled bool `json:"peltier_enabled"` // false = Peltier dinonaktifkan
	FanEnabled     bool `json:"fan_enabled"`     // false = fan dinonaktifkan
}

// DefaultSettings = isi tabel settings untuk setiap produk baru.
var DefaultSettings = [][2]string{
	{KeyTempThresholdC, "35"},
	{KeyGasThreshold, "1000"},
	{KeyWeightToleranceG, "1000"},
	{KeyAlertTempEnabled, "true"},
	{KeyAlertGasEnabled, "true"},
	{KeyAlertWeightDownOn, "true"},
	{KeyAlertWeightUpOn, "true"},
	{KeyPeltierEnabled, "true"},
	{KeyFanEnabled, "true"},
}
