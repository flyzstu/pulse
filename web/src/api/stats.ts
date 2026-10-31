import { requestData } from "./client";
import type { Stats } from "./types";

export function getStats(): Promise<Stats> {
  return requestData<Stats>("/api/v1/stats");
}
