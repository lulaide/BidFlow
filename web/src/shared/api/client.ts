export async function fetchHealth(): Promise<{
  status: string;
  instance_id: string;
  server_now: string;
}> {
  const res = await fetch('/api/health', { credentials: 'same-origin' });
  if (!res.ok) {
    throw new Error(`Health check failed: ${res.status}`);
  }
  return res.json();
}
