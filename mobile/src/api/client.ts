export type PhotoItem = {
  key: string;
  name: string;
  dir: string;
  lib: string;
  kind: "image" | "video";
  w: number;
  h: number;
  shot: number;
  size: number;
  dur?: number;
  v: number;
  fav: boolean;
};

export type Library = {
  id: string;
  name: string;
  path: string;
  available: boolean;
  count: number;
  bytes: number;
};

export type ApiContext = { baseUrl: string; token?: string };

export async function apiGet<T>(ctx: ApiContext, path: string): Promise<T> {
  if (!ctx.baseUrl) throw new Error("Connect to your computer in Settings first.");
  const response = await fetch(ctx.baseUrl + path, {
    headers: ctx.token ? { "X-OCD-Token": ctx.token } : {}
  });
  const payload = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(payload.error ?? `OCD returned ${response.status}`);
  return payload as T;
}

export async function apiPost<T>(ctx: ApiContext, path: string, body: unknown): Promise<T> {
  if (!ctx.baseUrl) throw new Error("Connect to your computer in Settings first.");
  const response = await fetch(ctx.baseUrl + path, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      ...(ctx.token ? { "X-OCD-Token": ctx.token } : {})
    },
    body: JSON.stringify(body)
  });
  const payload = await response.json();
  if (!response.ok || payload.error) throw new Error(payload.error ?? `OCD returned ${response.status}`);
  return payload as T;
}

export function thumbnailUrl(baseUrl: string, item: PhotoItem, width = 480) {
  return `${baseUrl}/api/t?k=${encodeURIComponent(item.key)}&w=${width}&v=${item.v}`;
}

export function originalUrl(baseUrl: string, item: { key: string }) {
  return `${baseUrl}/api/orig?k=${encodeURIComponent(item.key)}`;
}

export function formatBytes(value: number) {
  if (!value) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let amount = value;
  let index = 0;
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024;
    index += 1;
  }
  return `${amount.toFixed(index > 1 ? 1 : 0)} ${units[index]}`;
}
