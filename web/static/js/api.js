export const LAST_TENANT_SLUG_KEY = 'serambi_last_tenant_slug';

export class ApiError extends Error {
  constructor(status, code, message) {
    super(message || `HTTP ${status}`);
    this.status = status;
    this.code = code || 'api_error';
  }
}

export async function requestJson(url, options = {}) {
  const headers = new Headers(options.headers || {});
  if (options.body && !(options.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...options,
    headers,
  });
  const ct = res.headers.get('content-type') || '';
  const data = ct.includes('application/json') ? await res.json().catch(() => null) : null;
  if (!res.ok) {
    throw new ApiError(res.status, data?.error, data?.message || res.statusText);
  }
  return data;
}

export const apiClient = {
  async probeProviders() {
    if (typeof window === 'undefined' || typeof fetch !== 'function') return null;
    if (/(?:^|[?&])mode=demo(?:&|$)/i.test(window.location.search)) return null;
    try {
      const res = await fetch('/api/v1/auth/providers', { credentials: 'same-origin' });
      const ct = res.headers.get('content-type') || '';
      if (!res.ok || !ct.includes('application/json')) return null;
      return await res.json();
    } catch {
      return null;
    }
  },
  getMe: () => requestJson('/api/v1/auth/me'),
  loginEmail: (email, password) =>
    requestJson('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    }),
  registerOwner: (payload) =>
    requestJson('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  loginPin: (tenant_slug, username, pin) =>
    requestJson('/api/v1/auth/login-pin', {
      method: 'POST',
      body: JSON.stringify({ tenant_slug, username, pin }),
    }),
  getStaffRoster: (tenantSlug) =>
    requestJson(`/api/v1/auth/staff-roster?tenant_slug=${encodeURIComponent(tenantSlug)}`),
  logout: () => requestJson('/api/v1/auth/logout', { method: 'POST' }),
  listStaff: () => requestJson('/api/v1/staff'),
  createStaff: (payload) =>
    requestJson('/api/v1/staff', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateStaff: (id, payload) =>
    requestJson(`/api/v1/staff/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
};
