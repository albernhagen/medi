package openmeteo

import "time"

// ForecastAPIResponse is the Open-Meteo answer to the forecast request (request 1): every model in
// modelVars, the hourly variables in hourlyVars and no daily variables. Its columns follow those two lists
// in client.go; keep them in step. The dashboard's small snow and wind request decodes into it too, with
// only its own columns set.
//
// Every hourly value column is a slice of pointers. Open-Meteo sends null when a model has no value for a
// time (outside its area or past its forecast length); a nil element keeps that apart from a real 0. A
// column can also be absent (nil slice) or shorter than the time list.
type ForecastAPIResponse struct {
	// FetchedAt is when Medi got this answer from Open-Meteo. It is not part of Open-Meteo's JSON; the
	// caching client sets it, so an answer served from the cache keeps its own time.
	FetchedAt time.Time `json:"-"`
	// Conditions is the point's answer to the conditions request (request 2), nil when that request failed
	// or was not made. The caching client sets it on a copy; it is not part of Open-Meteo's JSON.
	Conditions *ConditionsAPIResponse `json:"-"`
	// UpperAir is the point's answer to the upper-air request (request 3), nil when that request failed or was
	// not made. The caching client sets it on a copy; it is not part of Open-Meteo's JSON.
	UpperAir             *UpperAirAPIResponse `json:"-"`
	Latitude             float64              `json:"latitude"`
	Longitude            float64              `json:"longitude"`
	GenerationtimeMs     float64              `json:"generationtime_ms"`
	UtcOffsetSeconds     int                  `json:"utc_offset_seconds"`
	Timezone             string               `json:"timezone"`
	TimezoneAbbreviation string               `json:"timezone_abbreviation"`
	Elevation            float64              `json:"elevation"`
	Hourly               struct {
		Time                                  []string   `json:"time"`
		Temperature2MNcepNbmConus             []*float64 `json:"temperature_2m_ncep_nbm_conus"`
		PrecipitationNcepNbmConus             []*float64 `json:"precipitation_ncep_nbm_conus"`
		RainNcepNbmConus                      []*float64 `json:"rain_ncep_nbm_conus"`
		SnowfallNcepNbmConus                  []*float64 `json:"snowfall_ncep_nbm_conus"`
		WindSpeed10MNcepNbmConus              []*float64 `json:"wind_speed_10m_ncep_nbm_conus"`
		WindDirection10MNcepNbmConus          []*int     `json:"wind_direction_10m_ncep_nbm_conus"`
		WindGusts10MNcepNbmConus              []*float64 `json:"wind_gusts_10m_ncep_nbm_conus"`
		FreezingLevelHeightNcepNbmConus       []*float64 `json:"freezing_level_height_ncep_nbm_conus"`
		CloudCoverNcepNbmConus                []*int     `json:"cloud_cover_ncep_nbm_conus"`
		SnowDepthNcepNbmConus                 []*float64 `json:"snow_depth_ncep_nbm_conus"`
		Temperature2MEcmwfIfs                 []*float64 `json:"temperature_2m_ecmwf_ifs"`
		PrecipitationEcmwfIfs                 []*float64 `json:"precipitation_ecmwf_ifs"`
		RainEcmwfIfs                          []*float64 `json:"rain_ecmwf_ifs"`
		SnowfallEcmwfIfs                      []*float64 `json:"snowfall_ecmwf_ifs"`
		WindSpeed10MEcmwfIfs                  []*float64 `json:"wind_speed_10m_ecmwf_ifs"`
		WindDirection10MEcmwfIfs              []*int     `json:"wind_direction_10m_ecmwf_ifs"`
		WindGusts10MEcmwfIfs                  []*float64 `json:"wind_gusts_10m_ecmwf_ifs"`
		FreezingLevelHeightEcmwfIfs           []*float64 `json:"freezing_level_height_ecmwf_ifs"`
		CloudCoverEcmwfIfs                    []*int     `json:"cloud_cover_ecmwf_ifs"`
		SnowDepthEcmwfIfs                     []*float64 `json:"snow_depth_ecmwf_ifs"`
		Temperature2MEcmwfAifs025Single       []*float64 `json:"temperature_2m_ecmwf_aifs025_single"`
		PrecipitationEcmwfAifs025Single       []*float64 `json:"precipitation_ecmwf_aifs025_single"`
		RainEcmwfAifs025Single                []*float64 `json:"rain_ecmwf_aifs025_single"`
		SnowfallEcmwfAifs025Single            []*float64 `json:"snowfall_ecmwf_aifs025_single"`
		WindSpeed10MEcmwfAifs025Single        []*float64 `json:"wind_speed_10m_ecmwf_aifs025_single"`
		WindDirection10MEcmwfAifs025Single    []*int     `json:"wind_direction_10m_ecmwf_aifs025_single"`
		WindGusts10MEcmwfAifs025Single        []*float64 `json:"wind_gusts_10m_ecmwf_aifs025_single"`
		FreezingLevelHeightEcmwfAifs025Single []*float64 `json:"freezing_level_height_ecmwf_aifs025_single"`
		CloudCoverEcmwfAifs025Single          []*int     `json:"cloud_cover_ecmwf_aifs025_single"`
		SnowDepthEcmwfAifs025Single           []*float64 `json:"snow_depth_ecmwf_aifs025_single"`
		Temperature2MGfsSeamless              []*float64 `json:"temperature_2m_gfs_seamless"`
		PrecipitationGfsSeamless              []*float64 `json:"precipitation_gfs_seamless"`
		RainGfsSeamless                       []*float64 `json:"rain_gfs_seamless"`
		SnowfallGfsSeamless                   []*float64 `json:"snowfall_gfs_seamless"`
		WindSpeed10MGfsSeamless               []*float64 `json:"wind_speed_10m_gfs_seamless"`
		WindDirection10MGfsSeamless           []*int     `json:"wind_direction_10m_gfs_seamless"`
		WindGusts10MGfsSeamless               []*float64 `json:"wind_gusts_10m_gfs_seamless"`
		FreezingLevelHeightGfsSeamless        []*float64 `json:"freezing_level_height_gfs_seamless"`
		CloudCoverGfsSeamless                 []*int     `json:"cloud_cover_gfs_seamless"`
		SnowDepthGfsSeamless                  []*float64 `json:"snow_depth_gfs_seamless"`
		Temperature2MNcepAigfs025             []*float64 `json:"temperature_2m_ncep_aigfs025"`
		PrecipitationNcepAigfs025             []*float64 `json:"precipitation_ncep_aigfs025"`
		RainNcepAigfs025                      []*float64 `json:"rain_ncep_aigfs025"`
		SnowfallNcepAigfs025                  []*float64 `json:"snowfall_ncep_aigfs025"`
		WindSpeed10MNcepAigfs025              []*float64 `json:"wind_speed_10m_ncep_aigfs025"`
		WindDirection10MNcepAigfs025          []*int     `json:"wind_direction_10m_ncep_aigfs025"`
		WindGusts10MNcepAigfs025              []*float64 `json:"wind_gusts_10m_ncep_aigfs025"`
		FreezingLevelHeightNcepAigfs025       []*float64 `json:"freezing_level_height_ncep_aigfs025"`
		CloudCoverNcepAigfs025                []*int     `json:"cloud_cover_ncep_aigfs025"`
		SnowDepthNcepAigfs025                 []*float64 `json:"snow_depth_ncep_aigfs025"`
		Temperature2MGemSeamless              []*float64 `json:"temperature_2m_gem_seamless"`
		PrecipitationGemSeamless              []*float64 `json:"precipitation_gem_seamless"`
		RainGemSeamless                       []*float64 `json:"rain_gem_seamless"`
		SnowfallGemSeamless                   []*float64 `json:"snowfall_gem_seamless"`
		WindSpeed10MGemSeamless               []*float64 `json:"wind_speed_10m_gem_seamless"`
		WindDirection10MGemSeamless           []*int     `json:"wind_direction_10m_gem_seamless"`
		WindGusts10MGemSeamless               []*float64 `json:"wind_gusts_10m_gem_seamless"`
		FreezingLevelHeightGemSeamless        []*float64 `json:"freezing_level_height_gem_seamless"`
		CloudCoverGemSeamless                 []*int     `json:"cloud_cover_gem_seamless"`
		SnowDepthGemSeamless                  []*float64 `json:"snow_depth_gem_seamless"`
		Temperature2MIconSeamless             []*float64 `json:"temperature_2m_icon_seamless"`
		PrecipitationIconSeamless             []*float64 `json:"precipitation_icon_seamless"`
		RainIconSeamless                      []*float64 `json:"rain_icon_seamless"`
		SnowfallIconSeamless                  []*float64 `json:"snowfall_icon_seamless"`
		WindSpeed10MIconSeamless              []*float64 `json:"wind_speed_10m_icon_seamless"`
		WindDirection10MIconSeamless          []*int     `json:"wind_direction_10m_icon_seamless"`
		WindGusts10MIconSeamless              []*float64 `json:"wind_gusts_10m_icon_seamless"`
		FreezingLevelHeightIconSeamless       []*float64 `json:"freezing_level_height_icon_seamless"`
		CloudCoverIconSeamless                []*int     `json:"cloud_cover_icon_seamless"`
		SnowDepthIconSeamless                 []*float64 `json:"snow_depth_icon_seamless"`
		Temperature2MNcepRrfsConus            []*float64 `json:"temperature_2m_ncep_rrfs_conus"`
		PrecipitationNcepRrfsConus            []*float64 `json:"precipitation_ncep_rrfs_conus"`
		RainNcepRrfsConus                     []*float64 `json:"rain_ncep_rrfs_conus"`
		SnowfallNcepRrfsConus                 []*float64 `json:"snowfall_ncep_rrfs_conus"`
		WindSpeed10MNcepRrfsConus             []*float64 `json:"wind_speed_10m_ncep_rrfs_conus"`
		WindDirection10MNcepRrfsConus         []*int     `json:"wind_direction_10m_ncep_rrfs_conus"`
		WindGusts10MNcepRrfsConus             []*float64 `json:"wind_gusts_10m_ncep_rrfs_conus"`
		FreezingLevelHeightNcepRrfsConus      []*float64 `json:"freezing_level_height_ncep_rrfs_conus"`
		CloudCoverNcepRrfsConus               []*int     `json:"cloud_cover_ncep_rrfs_conus"`
		SnowDepthNcepRrfsConus                []*float64 `json:"snow_depth_ncep_rrfs_conus"`
	} `json:"hourly"`
}

// ConditionsAPIResponse is the Open-Meteo answer to the conditions request (request 2): no models
// parameter, so one value per hour for the point (Open-Meteo's best match), and each day's sunrise and
// sunset. Times are local to the point, like the forecast's.
type ConditionsAPIResponse struct {
	// FetchedAt is when Medi got this answer; the caching client sets it.
	FetchedAt time.Time `json:"-"`
	Timezone  string    `json:"timezone"`
	Hourly    struct {
		Time                     []string   `json:"time"`
		ApparentTemperature      []*float64 `json:"apparent_temperature"`
		RelativeHumidity2M       []*int     `json:"relative_humidity_2m"`
		PrecipitationProbability []*int     `json:"precipitation_probability"`
		CloudCoverLow            []*int     `json:"cloud_cover_low"`
		CloudCoverMid            []*int     `json:"cloud_cover_mid"`
		CloudCoverHigh           []*int     `json:"cloud_cover_high"`
		Visibility               []*float64 `json:"visibility"`
		WeatherCode              []*int     `json:"weather_code"`
		IsDay                    []*int     `json:"is_day"`
	} `json:"hourly"`
	Daily struct {
		Time    []string  `json:"time"`
		Sunrise []*string `json:"sunrise"`
		Sunset  []*string `json:"sunset"`
	} `json:"daily"`
}
