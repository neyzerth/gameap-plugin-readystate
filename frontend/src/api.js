// HTTP client for the plugin's own route (see http.go). The panel session
// cookie and the auth token from localStorage are both sent, same as the
// autostop plugin.
const STATE_API = '/api/plugins/readystate/state'

function headers() {
  const token = localStorage.getItem('auth_token')
  const out = { 'Content-Type': 'application/json' }
  if (token) out.Authorization = `Bearer ${token}`
  return out
}

export async function getState() {
  const res = await fetch(STATE_API, { credentials: 'include', headers: headers() })
  if (!res.ok) {
    const body = await res.json().catch(() => ({}))
    const err = new Error(body.error || `status ${res.status}`)
    err.status = res.status
    throw err
  }
  return res.json().catch(() => ({}))
}

// getServerState is best-effort: the block polls it, and a failed poll simply
// keeps the last known entry (or hides the block when there is none).
export async function getServerState(serverId) {
  try {
    const data = await getState()
    const entry = data?.servers?.[String(serverId)]
    return entry ?? null
  } catch (err) {
    console.error('readystate: cannot load the state', err)
    return null
  }
}
