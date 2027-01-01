"use server";
// Entry point: saves which models are off on the charts to the reader's account (MEDI-428). It runs on the
// Next.js server, which passes the session's token to the API; the browser never calls the API (ADR-0032).
// The list comes from the browser, so it is checked before the API is called; the API checks it again and
// takes the account from the token. Nothing is revalidated: the charts already show the choice.
import { saveModels } from "./load";
import { isModelList, type SaveModelsOutcome } from "./model-lines";

export async function saveChartModelsAction(hidden: unknown): Promise<SaveModelsOutcome> {
  return isModelList(hidden) ? saveModels(hidden) : "failed";
}
