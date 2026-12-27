/**
 * Vercel Edge Middleware — same-origin proxy to the Go API.
 * Set VARYAA_API_ORIGIN in the Vercel project (no trailing slash).
 * Set WEB_ORIGIN on the API to your Vercel deployment URL.
 */
export const config = {
  matcher: ['/api/:path*', '/livez', '/readyz'],
}

export default async function middleware(request) {
  const origin = process.env.VARYAA_API_ORIGIN
  if (!origin) {
    return new Response('VARYAA_API_ORIGIN is not configured on Vercel.', {
      status: 502,
      headers: { 'content-type': 'text/plain; charset=utf-8' },
    })
  }
  const base = origin.replace(/\/$/, '')
  const incoming = new URL(request.url)
  const target = `${base}${incoming.pathname}${incoming.search}`

  const headers = new Headers(request.headers)
  headers.delete('host')

  const init = {
    method: request.method,
    headers,
    redirect: 'manual',
  }
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    init.body = request.body
  }

  return fetch(target, init)
}