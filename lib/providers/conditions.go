package providers

// Weather condition mapping onto the icon: vocabulary in lib/icons
// (icons.Names()). Every name returned here must exist there; unknown codes
// fall back to fallbackIcon.

const fallbackIcon = "cloudy"

// wmoIcon maps a WMO weather code (Open-Meteo) to an icon name.
func wmoIcon(code int, day bool) string {
	switch code {
	case 0, 1:
		return dayNight(day, "clear-day", "clear-night")
	case 2:
		return dayNight(day, "partly-cloudy-day", "partly-cloudy-night")
	case 3:
		return "cloudy"
	case 45, 48:
		return "fog"
	case 51, 53, 55:
		return "drizzle"
	case 56, 57, 66, 67:
		return "sleet"
	case 61, 63, 65:
		return "rain"
	case 71, 73, 75, 77, 85, 86:
		return "snow"
	case 80, 81, 82:
		return dayNight(day, "showers-day", "showers-night")
	case 95, 96, 99:
		return "thunderstorm"
	}
	return fallbackIcon
}

var wmoText = map[int]string{
	0: "Clear sky", 1: "Mainly clear", 2: "Partly cloudy", 3: "Overcast",
	45: "Fog", 48: "Depositing rime fog",
	51: "Light drizzle", 53: "Moderate drizzle", 55: "Dense drizzle",
	56: "Light freezing drizzle", 57: "Dense freezing drizzle",
	61: "Slight rain", 63: "Moderate rain", 65: "Heavy rain",
	66: "Light freezing rain", 67: "Heavy freezing rain",
	71: "Slight snow fall", 73: "Moderate snow fall", 75: "Heavy snow fall", 77: "Snow grains",
	80: "Slight rain showers", 81: "Moderate rain showers", 82: "Violent rain showers",
	85: "Slight snow showers", 86: "Heavy snow showers",
	95: "Thunderstorm", 96: "Thunderstorm with slight hail", 99: "Thunderstorm with heavy hail",
}

// wmoConditions describes a WMO code in English.
func wmoConditions(code int) string {
	if s, ok := wmoText[code]; ok {
		return s
	}
	return "Unknown"
}

// owmIcon maps an OpenWeatherMap condition id to an icon name.
func owmIcon(id int, day bool) string {
	switch {
	case id >= 200 && id < 300:
		return "thunderstorm"
	case id >= 300 && id < 400:
		return "drizzle"
	case id >= 500 && id <= 504:
		return "rain"
	case id == 511 || (id >= 611 && id <= 616):
		return "sleet"
	case id >= 520 && id <= 531:
		return dayNight(day, "showers-day", "showers-night")
	case id >= 600 && id < 700:
		return "snow"
	case id >= 700 && id < 800:
		return "fog"
	case id == 800:
		return dayNight(day, "clear-day", "clear-night")
	case id == 801 || id == 802:
		return dayNight(day, "partly-cloudy-day", "partly-cloudy-night")
	case id == 803 || id == 804:
		return "cloudy"
	}
	return fallbackIcon
}

func dayNight(day bool, d, n string) string {
	if day {
		return d
	}
	return n
}
