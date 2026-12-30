// The live meeting room, the task board and copy buttons.
(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const bn = document.documentElement.lang === 'bn', digits = s => bn ? String(s).replace(/\d/g, d => '০১২৩৪৫৬৭৮৯'[d]) : String(s);

  document.addEventListener('click', async e => {
    const b = e.target.closest('[data-copy]'); if (!b) return;
    const f = document.getElementById(b.dataset.copy);
    try { await navigator.clipboard.writeText(f.value); } catch { f.select(); document.execCommand('copy'); }
    const old = b.innerHTML; b.textContent = b.dataset.done; setTimeout(() => { b.innerHTML = old; }, 1600);
  });

  // drag a task to another column; the buttons on the card do the same
  let card;
  document.addEventListener('dragstart', e => { card = e.target.closest?.('[data-card]'); if (card) { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', card.dataset.card); card.classList.add('drag'); } });
  document.addEventListener('dragend', () => { card?.classList.remove('drag'); $$('.col.over').forEach(c => c.classList.remove('over')); card = null; });
  document.addEventListener('dragover', e => { const c = e.target.closest?.('[data-col]'); if (!card || !c) return; e.preventDefault(); $$('.col.over').forEach(x => x !== c && x.classList.remove('over')); c.classList.add('over'); });
  document.addEventListener('drop', e => {
    const c = e.target.closest?.('[data-col]'); if (!card || !c || c.contains(card)) return; e.preventDefault();
    const f = $('form.moves', card), h = document.createElement('input'); h.type = 'hidden'; h.name = 'status'; h.value = c.dataset.col; f.append(h); f.requestSubmit();
  });

  const room = $('#room'); if (!room) return;
  const base = '/app/meetings/' + room.dataset.meeting, me = +room.dataset.me, words = JSON.parse(room.dataset.words), page = $('#page'), say = $('#saved');
  const skew = Date.now() / 1000 - room.dataset.now, busy = new Map(), wait = new WeakMap(); let queue = Promise.resolve(), stopped = false;

  const send = async (url, data) => {
    const r = await fetch(url, { method: 'POST', headers: { 'X-Room': '1' }, body: new URLSearchParams(data) });
    const j = await r.json().catch(() => ({}));
    if (r.redirected || r.status >= 500) throw new Error('no answer');
    return { status: r.status, ...j };
  };
  const note = (t, bad) => { if (say) { say.textContent = t; say.classList.toggle('bad', !!bad); } };
  const toast = t => { const n = document.createElement('div'); n.className = 'toast'; n.textContent = t; document.body.append(n); setTimeout(() => n.remove(), 5000); };
  const grow = t => { t.style.height = 'auto'; t.style.height = t.scrollHeight + 'px'; };
  const growAll = (r = document) => $$('.khata textarea', r).forEach(grow);

  // ---- saving a line
  const dirty = t => t.dataset.dirty === '1';
  const save = async li => {
    const t = $('textarea[name=text]', li); if (!t || !dirty(t) || busy.get(li.dataset.id) || $('.clash', li)) return;
    const text = t.value; busy.set(li.dataset.id, 1); note(words.saving);
    try {
      const r = await send(base + '/blocks/' + li.dataset.id, { text, version: li.dataset.v });
      if (r.status === 200) { li.dataset.v = r.version; if (t.value === text) { delete t.dataset.dirty; note(words.saved); } }
      else if (r.status === 409) clash(li, t, r);
      else { toast(r.error || words.waiting); note(r.error || words.waiting, 1); delete t.dataset.dirty; refresh(); }
    } catch { note(words.waiting, 1); setTimeout(() => save(li), 3000); }
    busy.delete(li.dataset.id);
    if (dirty(t) && t.value !== text) later(li);
  };
  const later = li => { clearTimeout(wait.get(li)); wait.set(li, setTimeout(() => save(li), 600)); };
  const clash = (li, t, r) => {
    const box = document.createElement('div'); box.className = 'clash'; box.setAttribute('role', 'alert');
    const p = document.createElement('p'), q = document.createElement('blockquote'), a = document.createElement('button'), b = document.createElement('button');
    p.textContent = `${r.by} ${words.clash}`; q.textContent = r.text; a.textContent = words.theirs; b.textContent = words.mine; a.type = b.type = 'button'; a.className = 'btn small'; b.className = 'btn small ghost';
    a.onclick = () => { t.value = r.text; li.dataset.v = r.version; delete t.dataset.dirty; box.remove(); grow(t); note(words.saved); refresh(); };
    b.onclick = () => { li.dataset.v = r.version; box.remove(); save(li); };
    box.append(p, q, a, b); $('.txt', li).append(box); note('');
  };

  // ---- taking over what others did
  let timer; const refresh = () => { clearTimeout(timer); timer = setTimeout(pull, 120); };
  const focused = el => el.contains(document.activeElement) && /^(TEXTAREA|SELECT|INPUT)$/.test(document.activeElement.tagName);
  const pull = async () => {
    if (stopped) return;
    let doc;
    try { const r = await fetch(location.pathname, { cache: 'no-store' }); if (r.status === 404) { stopped = true; toast(words.gone); setTimeout(() => location.assign('/app/meetings'), 1500); return; } if (!r.ok) return; doc = new DOMParser().parseFromString(await r.text(), 'text/html'); } catch { return; }
    if (!$('#page', doc)) return;
    ['mtop', 'folk', 'here', 'carry'].forEach(id => { const a = document.getElementById(id), b = doc.getElementById(id); if (a && b && !focused(a)) a.replaceChildren(...b.childNodes); });
    const now = $$('.part', page), next = $$('.part', $('#page', doc)), same = now.length === next.length && now.every((x, i) => x.id === next[i].id) && !!$('.composer', page) === !!$('.composer', $('#page', doc));
    if (!same) { if (!$$('textarea', page).some(dirty)) { page.replaceChildren(...$('#page', doc).childNodes); growAll(); tick(); } return; }
    now.forEach((p, i) => {
      p.className = next[i].className; $('.parthead', p).replaceWith($('.parthead', next[i]));
      const list = $('.lines', p), fresh = $$(':scope>.block', $('.lines', next[i])), keep = new Set(fresh.map(x => x.id));
      $$(':scope>.block', list).forEach(x => { if (!keep.has(x.id) && !(focused(x) && dirty($('textarea', x)))) x.remove(); });
      let prev = null;
      fresh.forEach(f => {
        let cur = document.getElementById(f.id);
        if (cur && !list.contains(cur)) { cur.remove(); cur = null; }
        if (!cur) { prev ? prev.after(f) : list.prepend(f); cur = f; $$('textarea', f).forEach(grow); }
        else if (cur.dataset.sig !== f.dataset.sig) {
          const t = $('textarea[name=text]', cur);
          if (t && (focused(cur) || dirty(t))) {
            const mine = dirty(t) || busy.get(cur.dataset.id);
            if (!mine) { const at = t.selectionStart; if (t.value !== $('textarea', f).value) { t.value = $('textarea', f).value; if (document.activeElement === t) t.setSelectionRange(at, at); } cur.dataset.v = f.dataset.v; grow(t); }
            cur.className = f.className; cur.dataset.kind = f.dataset.kind; $('.mark', cur).replaceWith($('.mark', f));
            if (!$('.marks', cur).contains(document.activeElement)) $('.marks', cur).replaceWith($('.marks', f));
            if (!$('.extra', cur).contains(document.activeElement)) { $('.extra', cur).replaceWith($('.extra', f)); if (!mine) cur.dataset.sig = f.dataset.sig; }
          } else { cur.replaceWith(f); cur = f; $$('textarea', f).forEach(grow); }
        }
        if (prev ? prev.nextElementSibling !== cur : list.firstElementChild !== cur) { if (!focused(cur)) prev ? prev.after(cur) : list.prepend(cur); }
        prev = cur;
      });
    });
    tick();
  };

  // ---- writing
  let typed = 0;
  const typing = block => { if (Date.now() - typed > 2500) { typed = Date.now(); send(base + '/typing', { block }).catch(() => {}); } };
  page.addEventListener('input', e => {
    const t = e.target; if (t.name !== 'text') return; grow(t);
    const li = t.closest('.block'); typing(li ? li.dataset.id : 0);
    if (li) { t.dataset.dirty = '1'; later(li); }
  });
  page.addEventListener('focusout', e => {
    const li = e.target.closest?.('.block'); if (!li || e.target.name !== 'text') return;
    if (dirty(e.target)) save(li);
    else if (!e.target.value.trim() && !li.contains(e.relatedTarget)) send(`${base}/blocks/${li.dataset.id}/delete`, { version: li.dataset.v }).then(refresh).catch(() => {});
    else refresh();
  });
  const compose = (form, text) => {
    const t = $('textarea', form); if (!text.trim()) return;
    const last = $$('.block', form.parentElement).at(-1), item = $('[name=agenda]', form).value;
    queue = queue.then(async () => {
      note(words.saving);
      for (;;) {
        try {
          const r = await send(base + '/blocks', { text, agenda: item });
          if (r.status !== 200) { toast(r.error || words.waiting); note(r.error || '', 1); if (!t.value) { t.value = text; grow(t); } } else note(words.saved);
          break;
        } catch { note(words.waiting, 1); await new Promise(r => setTimeout(r, 3000)); }
      }
      refresh();
    });
    return last;
  };
  page.addEventListener('keydown', async e => {
    const t = e.target; if (t.name !== 'text' || e.isComposing) return;
    const li = t.closest('.block'), form = t.closest('.composer');
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      if (form) { const v = t.value; t.value = ''; grow(t); compose(form, v); return; }
      if (dirty(t)) await save(li);
      if (!t.value.trim()) return;
      try { const r = await send(base + '/blocks', { text: '', after: li.dataset.id }); if (r.status === 200) { await pull(); $('#b' + r.id + ' textarea')?.focus(); } } catch { note(words.waiting, 1); }
    } else if (e.key === 'Backspace' && li && !t.value) {
      e.preventDefault(); const p = li.previousElementSibling || li.nextElementSibling; ($('textarea', p || li.closest('.part').querySelector('.composer')))?.focus();
    } else if (e.altKey && li && { KeyD: 1, KeyT: 1, KeyQ: 1 }[e.code]) {
      e.preventDefault(); const kind = { KeyD: 'decision', KeyT: 'action', KeyQ: 'question' }[e.code];
      if (dirty(t)) await save(li);
      send(`${base}/blocks/${li.dataset.id}/mark`, { kind: li.dataset.kind === kind ? 'note' : kind }).then(refresh).catch(() => note(words.waiting, 1));
    }
  });
  room.addEventListener('submit', async e => {
    const f = e.target; if (f.method === 'dialog') return;
    if (f.classList.contains('composer')) { e.preventDefault(); const t = $('textarea', f), v = t.value; t.value = ''; grow(t); compose(f, v); t.focus(); return; }
    if (f.classList.contains('lineform')) { e.preventDefault(); save(f.closest('.block')); return; }
    if (!('act' in f.dataset)) return;
    e.preventDefault(); const li = f.closest('.block'), t = li && $('textarea[name=text]', li);
    if (t && dirty(t)) await save(li);
    const url = e.submitter?.hasAttribute('formaction') ? e.submitter.formAction : f.action;
    document.activeElement?.blur?.();
    try {
      const r = await fetch(url, { method: 'POST', headers: { 'X-Room': '1' }, body: new URLSearchParams(new FormData(f, e.submitter)) });
      if ((r.headers.get('Content-Type') || '').includes('json')) { const j = await r.json(); if (j.error) toast(j.error); }
      else { const said = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('.flash'); if (said) toast(said.textContent); }
    } catch { note(words.waiting, 1); }
    refresh();
  });
  room.addEventListener('change', e => { const f = e.target.form; if (f && 'act' in f.dataset && e.target.name === 'present') f.requestSubmit(); });
  addEventListener('beforeunload', e => { if ($$('textarea', page).some(t => dirty(t))) e.preventDefault(); });

  // ---- live
  const es = new EventSource(base + '/live'); 
  es.addEventListener('room', refresh); es.onopen = refresh;
  addEventListener('pagehide', () => es.close());
  const writers = new Map();
  es.addEventListener('typing', e => {
    const d = JSON.parse(e.data); if (d.user === me) return;
    clearTimeout(writers.get(d.user)?.t); writers.get(d.user)?.n.remove();
    const n = document.createElement('em'); n.className = 'writes'; n.textContent = `${d.name} ${words.writes}…`;
    ((d.block && $('#b' + d.block + ' .txt')) || $('#here')).append(n);
    writers.set(d.user, { n, t: setTimeout(() => n.remove(), 4000) });
  });
  const clockText = s => { s = Math.max(0, Math.round(s)); return digits(String(Math.floor(s / 60)).padStart(2, '0') + ':' + String(s % 60).padStart(2, '0')); };
  const tick = () => $$('.clock[data-limit]', page).forEach(c => {
    const since = +c.dataset.since, used = +c.dataset.spent + (since ? Date.now() / 1000 - skew - since : 0); if (!since && !+c.dataset.spent) return;
    c.textContent = clockText(used) + ' / ' + clockText(c.dataset.limit * 60); c.classList.toggle('over', used > c.dataset.limit * 60);
  });
  setInterval(tick, 1000); tick(); growAll(); addEventListener('resize', () => growAll());
  document.fonts?.ready.then(() => growAll());
  if (location.hash.startsWith('#b')) $(location.hash)?.classList.add('spot');

  // ---- dictation, only where the browser offers it
  const Rec = window.SpeechRecognition || window.webkitSpeechRecognition, box = $('#dictate');
  if (Rec && box) {
    box.hidden = false; const btn = $('button', box), heard = $('.heard', box), dlg = $('#micnote'); let rec, on = false, target;
    page.addEventListener('focusin', e => { target = e.target.closest('.part') || target; });
    const stop = () => { on = false; rec?.stop(); btn.classList.remove('on'); heard.textContent = ''; };
    const start = () => {
      rec = new Rec(); rec.lang = $('select', box).value; rec.continuous = true; rec.interimResults = true; on = true; btn.classList.add('on'); heard.textContent = words.listening;
      rec.onresult = e => {
        let part = '';
        for (let i = e.resultIndex; i < e.results.length; i++) { if (e.results[i].isFinal) { const f = $('.composer', target?.isConnected ? target : ($('.part.running', page) || $('.part', page))); if (f) compose(f, e.results[i][0].transcript.trim()); } else part += e.results[i][0].transcript; }
        heard.textContent = part || words.listening;
      };
      rec.onerror = e => { if (e.error === 'no-speech') return; toast(e.error === 'not-allowed' ? words.blocked : words.stopped); stop(); };
      rec.onend = () => { if (on) try { rec.start(); } catch { stop(); } };
      rec.start();
    };
    btn.onclick = () => { if (on) return stop(); if (localStorage.getItem('dictation') === 'ok') return start(); dlg.showModal(); };
    dlg.onclose = () => { if (dlg.returnValue === 'ok') { localStorage.setItem('dictation', 'ok'); start(); } };
    $('select', box).onchange = () => { if (on) { stop(); setTimeout(start, 300); } };
  }
})();
