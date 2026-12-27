Each feature has its own file under `docs/features/`. Everything runs only on the local stack so far; the first deploy is milestone M8. What exists today:

- **Sign-in and invites:** `/sign-in` signs a test Google account in through the local Firebase emulator; real Google sign-in comes with the first deploy. Only invited emails get in. Every API route but health checks needs a signed-in, invited user. Andy adds, removes and lists invites with `apps/api/cmd/invite`.
- **Live forecast page:** enter a latitude and longitude on the home page to open `/forecast?latitude=…&longitude=…`. It shows the place name, elevation and time zone, a snow field over 5 days, a snow by model table (7 days on desktop, 5 on phones), and temperature, water and wind charts with a snow stake that reads every model at a chosen hour. Missing values show as gaps or dashes, never as zero.
- **Forecast models:** Open-Meteo's GEM, ECMWF, GFS, NBM and AIFS. Only models that cover the point are shown.
- **Probability view:** a Models/Probability switch in the snow field shows ensemble percentiles per hour and chances per day, from GFS, ECMWF and GEM ensembles.
- **NWS forecast discussion:** for a US point, streamed into its own section.
- **Environment Canada town forecast and alerts:** for a Canadian point, in place of the NWS discussion, plus a link to Avalanche Canada's Mountain Weather Forecast.
- **Avalanche forecast:** for US points from avalanche.org, for Canadian points from Avalanche Canada. It shows the danger rating, problems and the center's text, and follows the center's publish and expiry times.
- **Avalanche Canada public reports:** for a Canadian point, public reports within 50 km and 7 days, without the posters' names.
- **CAIC Regional Discussion:** the full text for one owner account only. Everyone else gets a link.
- **Saved areas and the areas dashboard:** `/areas`, the first page after sign-in, lists a user's saved areas and adds new ones. Areas can be renamed and deleted. `/forecast` offers "Save this area".
- **Today's conditions on the dashboard:** each area row shows today's snow, strongest gust and avalanche danger, or a plain message when part of it is missing.
- **App shell:** a top bar with the area header, navigation (a bottom bar on phones) and a light/dark switch.
- **Measured snow depth (API only, no page draws it yet):** the last 30 days of depth from the nearest SNOTEL station within 25 miles.
- **Daily digest (first version):** a command, run by hand against the local stack, that emails each invited user with saved areas a plain list of them. It delivers only to the local test inbox (Mailpit).
- **AI conditions summary (not shown to users yet):** Claude writes a short summary plus ride and avoid items by aspect and elevation band, what to watch, and data gaps. Code checks the answer, and suggestions appear only while the avalanche forecast is current and the ratings allow. Areas with the same forecast point and avalanche zone share one stored summary. No page or route serves it yet; it is planned for the area's forecast screen.
- **Limits:** daily caps on Open-Meteo and Claude calls, and at most 60 API requests a minute per signed-in user.
