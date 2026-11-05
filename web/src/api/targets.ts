import { requestData, request } from "./client";
import type { Priority } from "./types";

export type DeliveryTargetType = "bark" | "ntfy" | "webhook";

export interface DeliveryTarget {
  id: string;
  name: string;
  type: DeliveryTargetType;
  enabled: boolean;
  config: Record<string, any>;
  priorities: Priority[];
  channel_slugs: string[];
  created_at: string;
  updated_at: string;
}

export interface CreateDeliveryTargetInput {
  name: string;
  type: DeliveryTargetType;
  enabled?: boolean;
  config: Record<string, any>;
  priorities?: Priority[];
  channel_slugs?: string[];
}

export interface UpdateDeliveryTargetInput {
  name?: string;
  enabled?: boolean;
  config?: Record<string, any>;
  priorities?: Priority[];
  channel_slugs?: string[];
}

export async function listDeliveryTargets(): Promise<DeliveryTarget[]> {
  return requestData<DeliveryTarget[]>("/api/v1/delivery-targets");
}

export async function createDeliveryTarget(input: CreateDeliveryTargetInput): Promise<DeliveryTarget> {
  return requestData<DeliveryTarget>("/api/v1/delivery-targets", {
    method: "POST",
    body: input,
  });
}

export async function getDeliveryTarget(id: string): Promise<DeliveryTarget> {
  return requestData<DeliveryTarget>(`/api/v1/delivery-targets/${id}`);
}

export async function updateDeliveryTarget(id: string, input: UpdateDeliveryTargetInput): Promise<DeliveryTarget> {
  return requestData<DeliveryTarget>(`/api/v1/delivery-targets/${id}`, {
    method: "PATCH",
    body: input,
  });
}

export async function deleteDeliveryTarget(id: string): Promise<void> {
  await request<void>(`/api/v1/delivery-targets/${id}`, {
    method: "DELETE",
  });
}

export async function testDeliveryTarget(
  id: string,
  payload?: { title?: string; body?: string; priority?: string },
): Promise<{ success: boolean; message: string }> {
  return requestData<{ success: boolean; message: string }>(`/api/v1/delivery-targets/${id}/test`, {
    method: "POST",
    body: payload ?? {},
  });
}
