// Entry point for /benchmark (MEDI-369): every benchmark site's forecast scores, by model and days
// ahead. Any signed-in user may see it; the API checks the sign-in on every call.
import type { Metadata } from "next";
import { createMediApiClient, SignedOutError } from "../../lib/medi-api-client";
import { sessionToken, toSignIn } from "../areas/load";
import { BenchmarkView } from "./benchmark-view";

export const metadata: Metadata = { title: "Benchmark sites | Medi" };

const log = (message: string) => console.error(`[benchmark] ${message}`);

export default async function BenchmarkPage() {
  const token = await sessionToken();
  if (!token) toSignIn();
  const api = createMediApiClient({
    baseUrl: process.env.MEDI_API_URL,
    audience: process.env.MEDI_API_AUDIENCE,
    fetch: (url, init) => fetch(url, init),
    token,
    log,
  });
  try {
    return <BenchmarkView result={await api.getBenchmarkScores()} />;
  } catch (error) {
    if (error instanceof SignedOutError) toSignIn(error);
    throw error;
  }
}
