// The home page has nothing of its own: Medi starts on the Areas page (MEDI-413). Signed out,
// proxy.ts sends the visitor to the public page, /welcome, before this runs (ADR-0243).
import { redirect } from "next/navigation";
import { DASHBOARD_PATH } from "./sign-in/session";

export default function Home(): never {
  redirect(DASHBOARD_PATH);
}
