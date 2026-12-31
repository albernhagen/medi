package timezone

// usZones are the IANA zones used only in the United States and its territories, the area the National
// Weather Service covers. The offline time zone lookup follows the border.
var usZones = map[string]bool{
	"America/New_York": true, "America/Detroit": true, "America/Kentucky/Louisville": true,
	"America/Kentucky/Monticello": true, "America/Indiana/Indianapolis": true, "America/Indiana/Vincennes": true,
	"America/Indiana/Winamac": true, "America/Indiana/Marengo": true, "America/Indiana/Petersburg": true,
	"America/Indiana/Vevay": true, "America/Indiana/Tell_City": true, "America/Indiana/Knox": true,
	"America/Chicago": true, "America/Menominee": true, "America/North_Dakota/Center": true,
	"America/North_Dakota/New_Salem": true, "America/North_Dakota/Beulah": true, "America/Denver": true,
	"America/Boise": true, "America/Phoenix": true, "America/Los_Angeles": true, "America/Anchorage": true,
	"America/Juneau": true, "America/Sitka": true, "America/Metlakatla": true, "America/Yakutat": true,
	"America/Nome": true, "America/Adak": true, "Pacific/Honolulu": true, "America/Puerto_Rico": true,
	"America/St_Thomas": true, "Pacific/Guam": true, "Pacific/Saipan": true, "Pacific/Pago_Pago": true,
}

// IsUS reports whether zone is a time zone used only in the United States and its territories.
func IsUS(zone string) bool {
	return usZones[zone]
}
