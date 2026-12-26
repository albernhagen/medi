package timezone

// canadianZones are the IANA zones used only in Canada. The offline time zone lookup follows the border,
// so a point in one of these is in Canada and a US point never is.
var canadianZones = map[string]bool{
	"America/St_Johns": true, "America/Halifax": true, "America/Glace_Bay": true, "America/Moncton": true,
	"America/Goose_Bay": true, "America/Blanc-Sablon": true, "America/Toronto": true, "America/Montreal": true,
	"America/Nipigon": true, "America/Thunder_Bay": true, "America/Iqaluit": true, "America/Pangnirtung": true,
	"America/Atikokan": true, "America/Coral_Harbour": true, "America/Winnipeg": true, "America/Rainy_River": true,
	"America/Resolute": true, "America/Rankin_Inlet": true, "America/Regina": true, "America/Swift_Current": true,
	"America/Edmonton": true, "America/Cambridge_Bay": true, "America/Yellowknife": true, "America/Inuvik": true,
	"America/Creston": true, "America/Dawson_Creek": true, "America/Fort_Nelson": true, "America/Whitehorse": true,
	"America/Dawson": true, "America/Vancouver": true,
}

// IsCanadian reports whether zone is a time zone used only in Canada.
func IsCanadian(zone string) bool {
	return canadianZones[zone]
}
