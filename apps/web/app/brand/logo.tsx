// Medi's logo (design.md, Logo), drawn inline in the text colour so it follows the theme. An
// account that turned the full logo on sees the owner's uploaded artwork instead (MEDI-392), only
// ever through an img element: it is never inlined.
import { FULL_LOGO_PATH } from "../settings/logo-settings";
import { BARS_AND_M, LETTER_STROKE, LETTERS } from "./paths";

function Wordmark() {
  return (
    <>
      {BARS_AND_M.map((d) => (
        <path key={d} d={d} />
      ))}
      <g stroke="currentColor" strokeWidth={LETTER_STROKE}>
        {LETTERS.map((d) => (
          <path key={d} d={d} />
        ))}
      </g>
    </>
  );
}

/** The full logo artwork, served by /brand/full-logo to an account whose switch is on. */
export function FullLogo() {
  // A plain img: the artwork is one private file served by our own route, with nothing for
  // next/image to resize.
  return <img className="logo-wordmark logo-full" src={FULL_LOGO_PATH} alt="Medi" />;
}

/** The slanted bars and MEDI, for the top bar. */
export function LogoWordmark() {
  return (
    <svg
      className="logo-wordmark"
      viewBox="0 0 1949 367"
      fill="currentColor"
      role="img"
      aria-label="Medi"
    >
      <Wordmark />
    </svg>
  );
}

/**
 * The logo on its plate: white on a black tile with a white outline, the version Andy uses for the
 * project. The plate keeps its colours in both themes.
 */
export function LogoPlate() {
  return (
    <svg
      className="logo-plate"
      viewBox="-93 -180 2135 727"
      fill="currentColor"
      role="img"
      aria-label="Medi"
    >
      <rect className="logo-tile" x="-93" y="-180" width="2135" height="727" rx="86" />
      <rect
        x="-72"
        y="-159"
        width="2093"
        height="685"
        rx="66"
        fill="none"
        stroke="currentColor"
        strokeWidth="20"
      />
      <Wordmark />
    </svg>
  );
}
