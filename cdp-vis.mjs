const targets = await (await fetch('http://127.0.0.1:9337/json')).json()
const page = targets.find(t => t.type === 'page' && t.url.includes('5173'))
const ws = new WebSocket(page.webSocketDebuggerUrl)
let id = 0; const pending = new Map()
ws.onmessage = e => { const m = JSON.parse(e.data); if (m.id && pending.has(m.id)) { pending.get(m.id)(m.result); pending.delete(m.id) } }
await new Promise(r => (ws.onopen = r))
function send(method, params = {}) { return new Promise(res => { const i = ++id; pending.set(i, res); ws.send(JSON.stringify({ id: i, method, params })) }) }
await send('Runtime.enable')
await new Promise(r => setTimeout(r, 1500))
const out = await send('Runtime.evaluate', { expression: `
  (() => {
    const secs = [...document.querySelectorAll('main section')];
    return JSON.stringify(secs.map(s => ({id: s.id, h: (s.querySelector('h1,h2')?.innerText||'').replace(/\\n/g,' ').slice(0,60), textLen: s.innerText.length})));
  })()
`, returnByValue: true })
console.log(out.result.value)
ws.close()
