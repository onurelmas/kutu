const $ = id => document.getElementById(id);
let timer, active;
const tabs = new Set();
let detail = '', busy = false, statsAt = 0, healthDone = false;
// Panel yeniden başlarken ya da bağlantı koparken yenileme zinciri kopmasın
async function refresh() {
  try {
    await update();
  } catch (e) {
    console.error(e);
    $('diskwarn').hidden = false;
    $('diskwarn').textContent = 'Panele ulaşılamıyor, yeniden deneniyor...';
    clearTimeout(timer);
    timer = setTimeout(refresh, 3000);
  }
}
async function update() {
  const r = await fetch('/api/apps');
  const state = r.ok ? {kurulu: true} : await (await fetch('/api/durum')).json();
  // Kurulum formu yalnızca /installkutu adresinde ve süre açıkken görünür
  const form = !state.kurulu && location.pathname === '/installkutu' && state.kurulumAcik;
  $('login').hidden = r.ok || !state.kurulu; $('setup').hidden = !form; $('panel').hidden = !r.ok;
  $('notready').hidden = state.kurulu || form;
  $('notreadymsg').textContent = location.pathname === '/installkutu' ? 'Kurulum süresi doldu. Dokümanlara bakınız.' : 'Önce kurulumu yapınız. Kurulum için dokümanlara bakınız.';
  if (!r.ok) { clearTimeout(timer); closeSession(); return; }
  const data = await r.json();
  const pct = Number(r.headers.get('X-Disk'));
  const warnings = [];
  if (pct >= 80) warnings.push('Disk %' + pct + ' dolu. Yer açmazsan yedek ve yayınlama başarısız olabilir.');
  if (r.headers.get('X-Buyuk')) warnings.push(decodeURIComponent(r.headers.get('X-Buyuk')) + '.');
  if (r.headers.get('X-Dis')) warnings.push('Dış yedek alınamıyor: diski bağla, sonra bir uygulamayı yedekle.');
  $('diskwarn').hidden = !warnings.length;
  $('diskwarn').textContent = warnings.join(' ');
  const onResources = !document.querySelector('[data-page="resources"]').hidden;
  if (onResources && Date.now() - statsAt > 10000) stats();
  if (onResources && !healthDone) { healthDone = true; health(); }
  const cards = Object.entries(data).map(([app, info]) => card(app, info, false));
  $('list').replaceChildren(...(cards.length ? cards : [el('p', 'muted', 'Henüz uygulama yok. İlk uygulaman için bir zip yükle.')]));
  $('detail').replaceChildren(data[detail] ? card(detail, data[detail], true) : el('p', 'muted', detail + ' listede yok.'));
  if (!checked2fa) { checked2fa = true; need2fa(); }
  if (onResources && Date.now() - dashAt > 30000) dash();
  clearTimeout(timer); // aynı anda süren iki yenileme tek zincir bırakır
  timer = setTimeout(refresh, busy || Object.values(data).some(i => (i.Services || []).some(s => s.State !== 'çalışıyor' && s.State !== 'durduruldu')) ? 1500 : 5000);
}
const isStopped = s => s.State === 'durduruldu' || s.State.startsWith('kapalı');
function card(app, info, full) {
  const box = el('article'), services = info.Services || [];
  if (info.Orphan) { // yüklendi, derlendi ama yayına alınamadı
    const tools = el('div', 'actions', button('Yayına almayı dene', () => cmd('yayinla', app)), button('Yüklenen zip’i kaldır', () => cmd('vazgec', app)));
    box.append(el('header', '', el('h2', '', app), el('span', 'warn state', 'yüklendi, kurulmadı')), tools);
    return box;
  }
  const head = el('header', '', el('h2', '', app));
  if (info.Pending) head.append(el('span', 'warn state', 'yeni sürüm onay bekliyor'));
  const actions = el('div', 'actions');
  const add = (to, t, k, cls) => { const b = button(t, () => cmd(k, app)); if (cls) b.className = cls; to.append(b); };
  // Çalışana "Başlat", durmuşa "Durdur" gösterilmez; karışık durumda ikisi de gerekir
  const down = services.filter(isStopped).length;
  if (down) add(actions, 'Başlat', 'baslat', 'primary');
  if (down < services.length) add(actions, 'Durdur', 'durdur');
  actions.append(button('Zip ile güncelle', () => pickUpdate(app)));
  actions.append(button('Zip indir', () => downloadZip(app)));
  const upkeep = el('div', 'actions upkeep');
  if (full) {
    add(actions, 'Yedekle', 'yedekle'); add(actions, 'Log', 'log');
    if (info.Pending) { add(actions, 'Yeni sürümü yayına al', 'yayinla', 'primary'); add(actions, 'Vazgeç', 'vazgec'); }
    add(upkeep, 'Yeniden kur', 'yeniden-kur'); add(upkeep, 'İmajı güncelle', 'imaj-guncelle');
    if (info.Previous) add(upkeep, 'Önceki sürüme dön', 'geri');
    add(upkeep, 'Uygulamayı sil', 'sil', 'danger');
  } else {
    if (info.Pending) add(actions, 'Bekleyen yüklemeyi kaldır', 'vazgec');
    actions.append(button('Ayarlar', () => openApp(app)));
    // Kartın boş yerine basmak da ayrıntıyı açar
    box.classList.add('clickable');
    box.onclick = e => { if (!e.target.closest('button, a, input, select, .actions')) openApp(app); };
  }
  // İşlem sürerken düğmeler kapalı: tekrar tekrar basmaya gerek yok
  if (services.some(s => s.State.startsWith('⏳'))) {
    for (const b of [...actions.children, ...upkeep.children]) if (!['Ayarlar', 'Log'].includes(b.textContent)) b.disabled = true;
  }
  box.append(head, actions);
  // Kopyalar tek servis olarak gösterilir
  const levels = [], groups = new Map();
  for (const s of services) groups.set(s.Service, [...groups.get(s.Service) || [], s]);
  for (const copies of groups.values()) {
    const s = copies[0], n = copies.length;
    for (const c of copies) levels.push(level(c.State));
    const title = s.Service + (n > 1 ? ' × ' + n : '') + (s.Port ? ' :' + s.Port : '');
    const same = copies.every(c => c.State === s.State);
    const state = same ? s.State : copies.filter(c => c.State.startsWith('çalışıyor')).length + '/' + n + ' çalışıyor';
    const worst = copies.some(c => level(c.State) === 'bad') ? 'bad' : same ? level(s.State) : 'warn';
    const tools = c => [button('Canlı log', () => liveLog(c.Name)), button('Terminal', () => open_(c.Name)), button('Görev ekle', () => addTask(app, c.Name))];
    const extra = full ? (n > 1 ? 'gelen istekler bütün kopyalara paylaştırılır' : s.IP) : [n > 1 ? '' : s.IP, s.Domain].filter(Boolean).join(' · ');
    const line = el('div', 'svc ' + worst, el('span', 'info', el('b', '', title + ' '), el('span', 'muted', extra || '')), el('span', 'state', state));
    box.append(line);
    if (!full) continue;
    if (n === 1) line.append(...tools(s));
    box.append(settingsGrid(app, s));
    if (n > 1) for (const c of copies) box.append(el('div', 'svc copy ' + level(c.State), el('span', 'info', el('span', '', 'Kopya ' + (c.Index + 1) + ' '), el('span', 'muted', c.IP || '')), el('span', 'state', c.State), ...tools(c)));
  }
  if (full) box.append(upkeep);
  else {
    box.classList.add('clickable');
    box.onclick = e => { if (!e.target.closest('button')) openApp(app); };
  }
  box.classList.add('app', ['bad', 'warn', 'ok', 'off'].find(x => levels.includes(x)) || 'off');
  return box;
}

// Bir servisin bütün ayarları; her biri tıklanınca yalnızca kendisi değiştirilir
function settingsGrid(app, s) {
  const grid = el('div', 'props');
  const prop = (label, value, fn, empty) => {
    const b = el('button', 'prop' + (empty ? ' unset' : ''), el('span', '', label), el('b', '', String(value)));
    b.type = 'button'; b.onclick = fn; grid.append(b);
  };
  const links = (s.Links || []).join(', ');
  if (s.Port) {
    prop('Port', s.Port, () => editNet(app, s, 'port', 'Port', 'number', s.Port));
    prop('Kimler ulaşabilir', s.Domain ? 'Alan adından herkes (port: ' + (s.Open ? 'ağa açık)' : 'yalnızca bu bilgisayar)') : s.Open ? 'Ağdaki herkes' : 'Yalnızca bu bilgisayar', () => editNet(app, s, 'acik', 'Portu ağa aç', 'checkbox', s.Open));
    prop('Alan adı', s.Domain || 'Yok', () => editNet(app, s, 'alan', 'Alan adı (boş: kaldır)', 'text', s.Domain), !s.Domain);
  }
  // Verisi olan servis çoğaltılamaz
  if (!s.Data) prop('Kopya sayısı', s.Count || 1, () => editNet(app, s, 'adet', 'Kopya sayısı (1-8)', 'number', s.Count || 1));
  prop('Bağlı uygulamalar', links || 'Yok', () => editNet(app, s, 'bagli', 'Uygulama adları, virgülle (boş: kaldır)', 'text', links), !links);
  prop('RAM sınırı', s.RAM || '512m (varsayılan)', () => editLimit(app, s, 'ram', 'RAM, örn. 512m ya da 2g (boş: varsayılan)', s.RAM), !s.RAM);
  prop('İşlemci sınırı', s.CPU ? s.CPU + ' çekirdek' : 'Sınırsız', () => editLimit(app, s, 'cpu', 'Çekirdek sayısı, örn. 0.5 (boş: sınırsız)', s.CPU || ''), !s.CPU);
  prop('Disk uyarısı', s.DiskWarn ? s.DiskWarn + ' MB üstünde' : 'Kapalı', () => editLimit(app, s, 'uyari', 'Uyarı eşiği MB (boş: kapalı). Sınır değildir.', s.DiskWarn || ''), !s.DiskWarn);
  prop('Sunucu klasörleri', (s.Folders || []).join('; ') || 'Yok', () => editFolders(app, s), !s.Folders);
  const rootKeys = {postgres: ['POSTGRES_PASSWORD'], mariadb: ['MARIADB_ROOT_PASSWORD', 'MYSQL_ROOT_PASSWORD']}[s.DB] || [];
  for (const k of s.Env || []) {
    if (rootKeys.includes(k)) prop('Veritabanı root parolası', '••••••', () => editDBPassword(app, s));
    else prop(k, '••••••', () => editEnv(app, s, k));
  }
  prop('Ortam değişkeni', '+ Ekle', () => editEnv(app, s, ''), true);
  return grid;
}

async function editNet(ad, s, key, label, type, value) {
  const v = await ask(s.Service + ': ' + (key === 'acik' ? 'ağ erişimi' : label.split(' (')[0]), 'Uygulayınca uygulama yeniden kurulur ve kısa süre kapanır. Veri korunur.', 'Uygula', [[key, label, value, type]]);
  if (!v || !await verified()) return;
  const body = {ad, servis: s.Service, adet: String(s.Count || 0), port: String(s.Port || 0), alan: s.Domain || '', acik: s.Open ? 'evet' : '', bagli: (s.Links || []).join(','), ...v};
  // Tek kopyada kalan servis doğrudan bağlı kalsın (0)
  if (key === 'adet' && !s.Count && body.adet === '1') body.adet = '0';
  await stream('/api/ayarla', new URLSearchParams(body), 'Ayar');
}
async function editLimit(ad, s, key, label, value) {
  const note = key === 'uyari' ? 'Uygulama kapanmaz. Disk kullanımı 10 dakikada bir ölçülür.' : 'Uygulayınca uygulama yeni sınırla yeniden kurulur ve kısa süre kapanır. Veri korunur.';
  const v = await ask(s.Service + ' ayarı', note, 'Uygula', [[key, label, value]]);
  if (v && await verified()) await stream('/api/sinirla', new URLSearchParams({ad, servis: s.Service, ram: '=', cpu: '=', uyari: '=', ...v}), 'Ayar');
}
async function editFolders(ad, s) {
  const v = await strong('Sunucu klasörleri', 'Biçim: sunucu:uygulama:rw, birden fazlası noktalı virgülle. rw yoksa salt okunur. rw, görünür normal dosya ve klasörlere yazma izni verir. Gizli normal dosya/klasörlere (.env, .git) ve aynı inode'un görünür hard link adlarına uygulama UID'si için erişim engeli konur; önceden var olan aynı UID ACL'si ve dosyanın sahibi olan UID'nin izinleri değiştirilmez. Sembolik bağlar ve özel dosyalar ACL ile değiştirilmez. Gizli/özel girdiyi doğrudan içeren dizinde yeni dosya oluşturma, silme ve yeniden adlandırma engellenir. Kutu varsayılan ACL oluşturmaz; host üzerinden sonradan eklenen dosyalar için yeniden uygula. Kutu bu klasörleri yedeklemez. Boş bırakırsan bağlantı kaldırılır.', 'Uygula', [['klasorler', '/srv/dosyalar:/dosyalar:rw', (s.Folders || []).join('; ')], ['izin', 'Yazma izni ver ve gizli girdileri koru', false, 'checkbox'], ['riskli', '.ssh içeren klasöre yazılabilir bağlantıyı onaylıyorum', false, 'checkbox']]);
  if (v) await stream('/api/klasor', new URLSearchParams({ad, servis: s.Service, ...v}), 'Ayar');
}
async function editDBPassword(ad, s) {
  const v = await strong(s.Service + ': root parolası değişsin mi? Emin misin?', 'Parola veritabanının içinde değişir ve uygulama yeniden kurulur. Eski parolayı kullanan diğer servisler bağlanamaz; onlarda da güncellemen gerekir. Önce yedek alınır.', 'Parolayı değiştir',
    [['yeni', 'Yeni parola (en az 12; boşluk ve tırnak yok)', '', 'password'], ['yeni2', 'Yeni parola tekrar', '', 'password']]);
  if (!v) return;
  if (v.yeni !== v.yeni2) { toast('Parolalar aynı değil, hiçbir şey değişmedi', true); return; }
  $('out').textContent = 'Yedek alınıyor ve parola değiştiriliyor, bekle...';
  const r = await fetch('/api/parola', {method: 'POST', body: new URLSearchParams({ad, servis: s.Service, yeni: v.yeni})});
  $('out').textContent = await r.text();
  toast(r.ok ? 'Parola değiştirildi' : 'Parola değiştirilemedi', !r.ok);
  refresh();
}
async function editEnv(ad, s, key) {
  const fields = [['deger', key ? 'Yeni değer (boş: paneldeki değeri sil)' : 'Değer', '', 'password']];
  if (!key) fields.unshift(['anahtar', 'Değişken adı', '']);
  const v = await ask(s.Service + ': ' + (key || 'yeni değişken'), 'Kayıtlı değer güvenlik için gösterilmez. Uygulama yeniden kurulur.', 'Kaydet', fields);
  if (!v || !(key || v.anahtar) || !await verified()) return;
  const r = await fetch('/api/env', {method: 'POST', body: new URLSearchParams({ad, servis: s.Service, anahtar: key, ...v})});
  $('out').textContent = await r.text();
  toast(r.ok ? 'Değişken kaydedildi' : 'Değişken kaydedilemedi', !r.ok);
  refresh();
}
function openApp(app) {
  detail = app;
  stopLog(); $('appbackups').replaceChildren(); $('detail').replaceChildren();
  show('app');
  refresh();
  backups(app, 'appbackups');
  tasks(app);
}
function el(tag, cls = '', ...kids) {
  const e = document.createElement(tag); e.className = cls; e.append(...kids); return e;
}
function level(state) {
  if (state.startsWith('UYARI') || state.startsWith('cevap')) return 'bad';
  if (state === 'durduruldu') return 'off';
  if (state.startsWith('kapalı')) return 'off';
  return state.startsWith('çalışıyor') ? 'ok' : 'warn';
}
function show(page) {
  if (![...document.querySelectorAll('[data-page]')].some(s => s.dataset.page === page)) page = 'resources';
  for (const s of document.querySelectorAll('[data-page]')) s.hidden = s.dataset.page !== page;
  for (const b of document.querySelectorAll('[data-go]')) b.toggleAttribute('aria-current', b.dataset.go === page);
  if (location.pathname !== '/installkutu') history.replaceState(null, '', '#' + page + (page === 'app' ? '/' + detail : ''));
}
function row(a, b = '') {
  const tr = document.createElement('tr');
  for (const t of [a, b, '']) tr.insertCell().textContent = t;
  return tr;
}
function button(label, fn) {
  const b = document.createElement('button'); b.textContent = label; b.onclick = fn; return b;
}
function toast(text, bad) {
  const t = el('div', bad ? 'bad' : 'ok', text);
  $('toasts').append(t);
  setTimeout(() => t.remove(), bad ? 8000 : 4000);
}
// Onay ve bilgi penceresi. Vazgeçilirse null, onaylanırsa alan değerleri döner.
function ask(title, text, ok, fields = []) {
  $('dt').textContent = title; $('dm').textContent = text; $('dok').textContent = ok;
  const inputs = fields.map(([key, label, value, type]) => {
    const i = el('input'); i.name = key; i.type = type || 'text'; i.value = value ?? ''; i.autocomplete = 'off';
    if (type === 'checkbox') { i.checked = !!value; i.value = 'evet'; }
    return el('label', '', label, i);
  });
  $('df').replaceChildren(...inputs);
  const d = $('dlg'); d.returnValue = ''; d.showModal();
  inputs[0]?.lastChild.focus();
  return new Promise(done => d.addEventListener('close', () => {
    const v = d.returnValue === 'ok' ? Object.fromEntries(inputs.map(l => [l.lastChild.name, l.lastChild.type === 'checkbox' && !l.lastChild.checked ? '' : l.lastChild.value])) : null;
    $('df').replaceChildren();
    done(v);
  }, {once: true}));
}
// Sunucu çıktısını geldikçe gösterir; son satırdaki işaret sonucu bildirir
function stream(url, body, title, before = '') {
  if (busy) { toast('Süren bir işlem var, bitmesini bekle', true); return Promise.resolve({ok: false, text: before}); }
  busy = true;
  return new Promise(done => {
    const x = new XMLHttpRequest(), out = $('out');
    const paint = t => { out.textContent = before + title + '\n' + tidy(t); out.scrollTop = out.scrollHeight; };
    x.open('POST', url);
    if (body instanceof Blob) x.upload.onprogress = e => {
      $('bar').hidden = e.loaded === e.total; $('bar').value = e.loaded / e.total;
      paint(e.loaded === e.total ? 'Yüklendi, derleniyor...' : 'Yükleniyor %' + Math.round(100 * e.loaded / e.total));
    };
    x.onprogress = () => paint(x.responseText.split('\0')[0]);
    x.onloadend = () => {
      busy = false; $('bar').hidden = true;
      const [text, mark] = x.responseText.split('\0');
      const ok = x.status === 200 && mark === 'OK';
      paint(text || (ok ? 'Tamam' : 'Bağlantı kesildi'));
      if (!/^(ONAY|YENI|FARKLIAD|ESKIVERI): /m.test(text)) toast(title + (ok ? ' tamamlandı' : ' başarısız'), !ok);
      if (text.includes('level=warning msg="StopSignal')) toast('Dikkat: bir konteyner zorla durduruldu, çıktıdaki uyarıya bak', true);
      refresh();
      done({ok, text: out.textContent + '\n'});
    };
    paint('İstek gönderildi, sıradaki adımlar burada görünecek...');
    x.send(body);
    setTimeout(refresh, 500);
  });
}
// Tehlikeli işlemler: başlık, risk, düğme. Her biri yeni bir doğrulama kodu ister.
const risks = {
  sil: ['silinsin mi?', 'Uygulama kapanır ve kaldırılır. Veri klasörleri korunur ama uygulamayı geri getirmek için yedek gerekir.', 'Sil'],
  geri: ['önceki sürüme dönsün mü?', 'Kod eski hale döner, veri aynı kalır. Eski kod yeni veriyle uyuşmazsa uygulama açılmayabilir.', 'Geri dön'],
  yayinla: ['için yeni sürüm yayına alınsın mı?', 'Yeni kod gerçek veriyle çalışır. Veriyi dönüştürürse geri dönmek için yedekten yükleme gerekebilir. Önce yedek alınır.', 'Yayına al'],
  'yeniden-kur': ['yeniden kurulsun mu?', 'Uygulama kısa süre kapanır. Konteynerin içinde elle yaptığın değişiklikler kaybolur; veri klasörleri korunur.', 'Yeniden kur'],
  'imaj-guncelle': ['için hazır imajlar güncellensin mi?', 'Yeni imaj veriyi dönüştürebilir veya uygulamayla uyuşmayabilir. Önce yedek alınır; açılmazsa eskisine dönülür.', 'Güncelle'],
};
const codeField = ['kod', 'Doğrulama kodu (yeni) veya kurtarma kodu', ''];
// Uyarıyı ve kodu tek pencerede sorar; kod doğruysa tek kullanımlık onay alır
async function strong(title, text, ok, fields = []) {
  const v = await ask(title, text, ok, [...fields, codeField]);
  if (!v) return null;
  const p = await fetch('/api/onay', {method: 'POST', body: new URLSearchParams({kod: v.kod, tek: '1'})});
  if (!p.ok) { toast(await p.text(), true); return null; }
  delete v.kod;
  return v;
}
const names = {'imaj-guncelle': 'İmaj güncelleme', 'yeniden-kur': 'Yeniden kurma', baslat: 'Başlatma', durdur: 'Durdurma', log: 'Log', sil: 'Silme', yedekle: 'Yedekleme', yayinla: 'Yayına alma', vazgec: 'Vazgeçme', geri: 'Geri dönüş'};
async function cmd(komut, ad) {
  const c = risks[komut];
  if (c && !await strong(ad + ' ' + c[0] + ' Emin misin?', c[1], c[2])) return;
  if (komut === 'durdur' && !await strong(ad + ' durdurulacak', 'Devam etmek için doğrulama kodunu gir.', 'Durdur')) return;
  if (komut === 'vazgec' && !(await ask(ad + ' için bekleyen yükleme kaldırılsın mı?', 'Yüklenen kod silinir. Çalışan sürüm ve veriler değişmez.', 'Kaldır') && await verified())) return;
  const r = await stream('/api/komut', new URLSearchParams({komut, ad}), names[komut]);
  if (r.ok && komut === 'sil') show('apps');
}
async function leftovers() {
  const r = await fetch('/api/kalinti');
  if (!r.ok) { toast(await r.text(), true); return; }
  const list = await r.json();
  $('leftovers').replaceChildren(...(list.length ? list.map(k => {
    const tr = row(k.ad, k.birimler.join(', '));
    const b = button('Kalıcı olarak sil', () => removeLeftover(k));
    b.className = 'danger';
    tr.lastChild.append(b);
    return tr;
  }) : [row('Kalıntı veri yok.')]));
}
async function removeLeftover(k) {
  if (!await strong(k.ad + ' verisi kalıcı olarak silinsin mi?', 'Şu veri birimleri silinecek ve geri alınamaz: ' + k.birimler.join(', '), 'Sil')) return;
  await stream('/api/kalinti', new URLSearchParams({ad: k.ad}), 'Veri silme');
  leftovers();
}
$('leftbtn').onclick = leftovers;
async function backups(ad, target = 'backups') {
  const r = await fetch('/api/yedekler?ad=' + ad);
  if (!r.ok) { $('out').textContent = await r.text(); return; }
  const rows = (await r.json() || []).reverse().map(y => {
    const app = y.app;
    const tr = row(app + ' · ' + new Date(y.startTime).toLocaleString('tr-TR'), y.description);
    tr.cells[2].append(button('geri yükle', () => restore(app, y.id)));
    if (target === 'backups') tr.cells[2].append(button('Yedekten ayrı kopya aç', async () => {
      const v = await ask('Yedekten ayrı kopya aç', 'Bu yedekten ayrı veri ve portla yeni bir uygulama açılır. Asıl uygulamaya dokunulmaz.', 'Kopyayı aç', [['yeni', 'Kopyanın adı', app + '-kopya']]);
      if (v && v.yeni) await copy([{ad: app, id: y.id, yeni: v.yeni}]);
    }));
    const c = document.createElement('input'); c.type = 'checkbox';
    c.onchange = () => { c.checked ? picked.set(y.id, app) : picked.delete(y.id); showPicked(); };
    c.checked = picked.has(y.id);
    if (target === 'backups') tr.cells[2].append(c);
    return tr;
  });
  $(target).replaceChildren(...(rows.length ? rows : [row('Henüz yedek yok')]));
}
const picked = new Map(); // yedek id -> uygulama
function showPicked() {
  $('multi').hidden = !picked.size;
  $('multi').textContent = 'Seçilen ' + picked.size + ' yedekten ayrı kopya aç';
}
async function copy(list) {
  if (!await verified()) return;
  let log = '';
  for (const x of list) log = (await stream('/api/kopya', new URLSearchParams(x), x.yeni + ' kopyası', log)).text;
}
$('all').onclick = () => backups('');
$('multi').onclick = async () => {
  const stamp = Date.now().toString(36).slice(-4);
  const list = [...picked].map(([id, ad], i) => ({ad, id, yeni: ad.slice(0, 20) + '-k' + stamp + i}));
  picked.clear(); showPicked();
  $('backups').replaceChildren();
  await copy(list);
};
async function restore(ad, id) {
  if (!await strong(ad + ' bu yedeğe dönsün mü? Emin misin?', 'Kod ve veri yedekteki hale döner; o tarihten sonra girilen veriler kaybolur. Önce şimdiki hal yedeklenir.', 'Geri yükle')) return;
  await stream('/api/geri-yukle', new URLSearchParams({ad, id}), 'Geri yükleme');
}
// Anlık yedek: sunucuda hazırlanır, sonra tarayıcı indirir
async function downloadZip(ad) {
  if (!await strong(ad + ' zip olarak indirilsin mi?', 'Uygulama kopyalama süresince kapanır. Zip bütün verileri ve parolaları şifresiz içerir; güvenli bir yerde sakla.', 'Hazırla ve indir')) return;
  const r = await stream('/api/disa-aktar', new URLSearchParams({ad}), 'Zip hazırlama');
  const m = r.text.match(/^İNDİR: ([0-9a-f]{32})$/m);
  if (r.ok && m) location.href = '/api/indir?' + new URLSearchParams({ad, anahtar: m[1]});
}
// Anlık yedek zip'i: ad, port, alan adı ve başlık sorulup aynı dosya yeniden yollanır
async function restoreZip(f, code, info, list) {
  $('dq').replaceChildren(el('pre', '', list));
  const fields = [['ad', 'Uygulama adı', info.ad], ...(info.port ? [['port', 'Port', info.port, 'number'], ['alan', 'Alan adı (boş: yok)', info.alan]] : []),
    ...(info.wp ? [['baslik', 'Site başlığı (boş: değişmez)', '']] : [])];
  const v = await strong(info.eskiAd + ' yedekten kurulsun mu?', new Date(info.tarih).toLocaleString('tr-TR') + ' anındaki veriler yüklenecek. Zip’teki kod sunucuda çalışır; yalnızca güvendiğin yedeği kur.', 'Kur', fields);
  $('dq').replaceChildren();
  if (v) await stream('/api/yukle?' + new URLSearchParams({izin: code, ...v}), f, 'Yedekten kurulum');
}
function pickUpdate(ad) {
  const i = el('input'); i.type = 'file'; i.accept = '.zip';
  i.onchange = () => send(i.files[0], {hedef: ad});
  i.click();
}
const discardNote = 'Vazgeçersen hiçbir şey kurulmaz, yüklediğin zip sunucuda tutulmaz.';
// Sunucu karar gerektiren her durumda durur; seçim eklenip aynı dosya yeniden yollanır
async function send(f, params = {}) {
  if (!f || !await verified()) return;
  for (;;) {
    const r = await stream('/api/yukle?' + new URLSearchParams(params), f, 'Yükleme');
    const fresh = r.text.match(/^YENI: (\{.*\})$/m);
    if (fresh) { // uygulamalar ekranı: her zaman yeni uygulama
      const n = JSON.parse(fresh[1]);
      const v = await ask('Yeni uygulama kurulacak', (n.hata ? n.hata + '. ' : '') + 'Mevcut bir uygulamayı güncellemek için o uygulamadaki “Zip ile güncelle” düğmesini kullan. ' + discardNote, 'Devam',
        [['ad', 'Uygulama adı', n.ad], ...(n.port ? [['port', 'Port', n.port, 'number'], ['alan', 'Alan adı (boş: yok)', n.alan]] : [])]);
      if (!v) return;
      params = v;
      continue;
    }
    const other = r.text.match(/^FARKLIAD: (\{.*\})$/m);
    if (other) {
      const n = JSON.parse(other[1]);
      if (!await ask('Zip’teki ad farklı', 'Bu zip “' + n.zip + '” adını taşıyor, “' + n.ad + '” güncellenecek. Doğru zip’i seçtiğinden emin ol. ' + discardNote, 'Devam')) return;
      params = {...params, farkliad: 'evet'};
      continue;
    }
    const leftover = r.text.match(/^ESKIVERI: (\{.*\})$/m);
    if (leftover) {
      const e = JSON.parse(leftover[1]);
      const v = await ask(e.ad + ' adına ait eski veri var', e.birimler.join(', ') + '. Varsayılan: eski veri eski-veri klasörüne alınır ve sıfırdan başlanır. Kutuyu işaretlersen eski veri yeni uygulamaya bağlanır (veritabanı parolası eskisiyle aynı olmalı). ' + discardNote, 'Devam', [['kullan', 'Eski veriyi kullan', false, 'checkbox']]);
      if (!v) return;
      params = {...params, eskiveri: v.kullan ? 'kullan' : 'arsivle'};
      continue;
    }
    const m = r.text.match(/^ONAY: ([0-9a-f]{64})$/m);
    if (!m) return;
    const list = r.text.split(/^ONAY: /m)[0];
    const snap = r.text.match(/^ANLIK: (\{.*\})$/m);
    if (snap) {
      if (params.hedef) { toast('Yedek zip’i güncelleme için kullanılamaz', true); return; }
      return restoreZip(f, m[1], JSON.parse(snap[1]), list);
    }
    const update = params.hedef;
    const risk = r.text.match(/^VERIRISKI: (\[.*\])$/m);
    if (risk) {
      const ok = await ask('Veri uyarısı', JSON.parse(risk[1]).join('; ') + '. Veri silinmez ama yeni sürüm onu görmez. ' + discardNote, 'Riski anladım');
      if (!ok) return;
      params = {...params, riskli: 'evet'};
    }
    $('dq').replaceChildren(el('pre', '', list));
    const ok = await strong(update ? 'Güncelleme onaylansın mı?' : 'İzinleri onaylıyor musun?', 'Bu kod sunucuda derlenip çalışacak. YENİ satırlar şu an yayında olmayan izinlerdir. ' + discardNote, update ? 'Güncellemeyi onayla' : 'Onayla ve kur');
    $('dq').replaceChildren();
    if (ok) await stream('/api/yukle?' + new URLSearchParams({...params, izin: m[1]}), f, 'Yükleme');
    return;
  }
}
async function open_(ad) {
  if (await strong(ad + ' terminali açılsın mı?', 'Terminaldeki komutlar veriyi kalıcı olarak silebilir.', 'Terminali aç')) connect('/terminal?ad=' + ad, ad);
}
function connect(path, label) {
  show('terminal');
  const box = el('div', 'screen'), term = new Terminal({rows: 24, cols: 80, fontSize: 14});
  const tab = {box, term, ws: new WebSocket('wss://' + location.host + path)};
  const name = button(label, () => select(tab)), close = button('×', () => closeTab(tab));
  close.setAttribute('aria-label', label + ' sekmesini kapat');
  tab.head = el('span', 'tab', name, close);
  tabs.add(tab); $('tabs').append(tab.head); $('term').append(box);
  $('termbox').hidden = false;
  term.open(box);
  const {ws} = tab, size = () => { if (ws.readyState === 1) ws.send(new TextEncoder().encode(term.cols + ',' + term.rows)); };
  ws.binaryType = 'arraybuffer';
  ws.onopen = size;
  ws.onmessage = e => term.write(new Uint8Array(e.data));
  ws.onclose = () => { if (tabs.has(tab)) term.write('\r\n[bağlantı kapandı]\r\n'); };
  term.onData(d => { if (ws.readyState === 1) ws.send(d); });
  term.onResize(size);
  select(tab);
}
function select(tab) {
  active = tab;
  for (const t of tabs) { t.box.hidden = t !== tab; t.head.classList.toggle('on', t === tab); }
  fit(); tab.term.focus();
}
// Görünen terminali kutusuna sığdırır (xterm'in fit eklentisiyle aynı hesap)
function fit() {
  if (!active || !active.box.clientWidth) return;
  const cell = active.term._core._renderService.dimensions.css.cell;
  if (!cell.width) return;
  const cols = Math.floor((active.box.clientWidth - 16) / cell.width), rows = Math.floor(active.box.clientHeight / cell.height);
  if (cols > 1 && rows > 1) active.term.resize(Math.min(cols, 500), Math.min(rows, 200));
}
function closeTab(tab) {
  tabs.delete(tab);
  tab.ws.close(); tab.term.dispose(); tab.box.remove(); tab.head.remove();
  if (active === tab) {
    active = null;
    const next = [...tabs].pop();
    if (next) select(next); else { $('termbox').hidden = true; full(false); }
  }
}
function full(on) {
  $('termbox').classList.toggle('full', on);
  $('full').textContent = on ? 'Küçült' : 'Tam ekran';
}
new ResizeObserver(() => fit()).observe($('term'));
$('full').onclick = () => { full(!$('termbox').classList.contains('full')); if (active) active.term.focus(); };
// Oturum bitince ekranda eski bilgi kalmasın
function closeSession() {
  checked2fa = false; $('need').hidden = true;
  dashAt = 0; statsAt = 0; healthDone = false;
  $('dlg').close(); stopLog();
  for (const t of [...tabs]) closeTab(t);
  picked.clear(); showPicked();
  $('host').reset(); $('host').hidden = true;
  $('env').reset(); $('env').hidden = true;
  for (const id of ['list', 'out', 'backups', 'events', 'meters', 'boxes', 'notices', 'detail', 'appbackups', 'toasts', 'tasks', 'saglik', 'charts', 'usage']) $(id).replaceChildren();
}
$('logout').onclick = async () => {
  await fetch('/cikis', {method: 'POST'});
  refresh();
};
$('audit').onclick = async () => {
  const r = await fetch('/api/islemler');
  if (!r.ok) return;
  $('events').replaceChildren(...(await r.json() || []).map(e => {
    const tr = row(new Date(e.zaman).toLocaleString('tr-TR') + ' · ' + e.kim, e.islem);
    tr.cells[2].textContent = e.ayrinti;
    return tr;
  }));
};
$('envopen').onclick = () => { $('env').hidden = !$('env').hidden; };
$('env').onsubmit = async e => {
  e.preventDefault();
  if (!await verified()) return;
  $('out').textContent = 'Kaydediliyor...';
  const r = await fetch('/api/env', {method: 'POST', body: new URLSearchParams({
    ad: $('eapp').value, servis: $('esvc').value, anahtar: $('ekey').value, deger: $('evalue').value})});
  $('evalue').value = '';
  $('out').textContent = (r.ok ? '' : 'HATA\n') + await r.text();
  refresh();
};
$('host').onsubmit = async e => {
  e.preventDefault();
  const r = await fetch('/api/sistem-terminali', {method: 'POST', body: new URLSearchParams({parola: $('hpw').value, kod: $('hcode').value})});
  $('host').reset();
  const text = await r.text();
  if (!r.ok) { $('out').textContent = text; return; }
  $('host').hidden = true;
  $('out').textContent = 'DİKKAT: bu terminal sunucuda root yetkisiyle çalışır.';
  connect('/sistem-terminali?bilet=' + text, 'root');
};
$('login').onsubmit = async e => {
  e.preventDefault();
  const r = await fetch('/giris', {method: 'POST', body: new URLSearchParams({parola: $('pw').value, kod: $('code').value})});
  $('pw').value = $('code').value = '';
  $('loginerr').textContent = r.ok ? '' : await r.text();
  refresh();
};
$('file').onchange = e => { send(e.target.files[0]); e.target.value = ''; };
for (const ev of ['dragover', 'dragleave', 'drop']) $('drop').addEventListener(ev, e => {
  e.preventDefault();
  $('drop').classList.toggle('on', ev === 'dragover');
  if (ev === 'drop') send(e.dataTransfer.files[0]);
});
for (const b of document.querySelectorAll('[data-go]')) b.onclick = () => {
  show(b.dataset.go);
  if (b.dataset.go === 'resources') { dash(); stats(); health(); }
  if (b.dataset.go === 'apps') refresh();
  if (b.dataset.go === 'backups') backups('');
  if (b.dataset.go === 'log') $('audit').click();
  if (b.dataset.go === 'terminal') hostInfo();
  if (b.dataset.go === 'notify') notices();
  if (b.dataset.go === 'settings') { prefs(); notifyPage(); }
};
function theme(t) {
  t ? document.documentElement.dataset.theme = t : delete document.documentElement.dataset.theme;
  $('theme').value = t;
}
$('theme').onchange = e => { theme(e.target.value); localStorage.setItem('theme', e.target.value); };
theme(localStorage.getItem('theme') || '');
$('back').onclick = () => show('apps');
const [page, name] = location.hash.slice(1).split('/');
detail = name || '';
show(page);
if (page === 'app') openApp(detail);
if (page === 'settings') { prefs(); notifyPage(); }
if (page === 'log') $('audit').click();
if (page === 'terminal') hostInfo();
if (page === 'notify') notices();
$('noticesbtn').onclick = () => notices();
for (const b of document.querySelectorAll('[data-set]')) b.onclick = () => {
  for (const g of document.querySelectorAll('[data-group]')) g.hidden = g.dataset.group !== b.dataset.set;
  for (const o of document.querySelectorAll('[data-set]')) o.setAttribute('aria-pressed', o === b);
};
document.querySelector('[data-set="genel"]').setAttribute('aria-pressed', 'true');

// İlk kurulum ve ayarlar
function newSecret() {
  const abc = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  return [...crypto.getRandomValues(new Uint8Array(32))].map(b => abc[b % 32]).join('');
}
function drawQR(target, secret) {
  const m = qrMatrix('otpauth://totp/Kutu:' + label(secret) + '?issuer=Kutu&secret=' + secret), ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 ' + m.length + ' ' + m.length); svg.setAttribute('class', 'qr');
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', m.flatMap((row, y) => row.map((on, x) => on ? 'M' + x + ' ' + y + 'h1v1h-1z' : '')).join(''));
  svg.append(path); target.replaceChildren(svg);
}
// Aynı telefondaki eski kayıtlardan ayırt etmek için
function label(s) { return 'kurulum-' + s.slice(0, 4); }
// Sayfa yenilense de okutulan karekod geçerli kalsın
const secret = sessionStorage.getItem('setup2fa') || newSecret();
sessionStorage.setItem('setup2fa', secret);
$('sname').textContent = 'Telefonda adı "' + label(secret) + '" olan kaydın kodunu gir. Eski Kutu kayıtlarını silebilirsin.';
fetch('/api/durum').then(r => r.json()).then(d => {
  if (!d.kurulu && Math.abs(Date.now() / 1000 - d.saat) > 30) $('serr').textContent = 'Uyarı: sunucu saati ile bu bilgisayarın saati farklı. Kurulumdan önce bilgisayarı yeniden başlat.';
});
drawQR($('sqr'), secret); $('skey').textContent = secret;
$('setup').onsubmit = async e => {
  e.preventDefault();
  if (!checkPass() || $('step2').hidden) return;
  $('serr').textContent = 'Kuruluyor...';
  const r = await fetch('/api/kurulum', {method: 'POST', body: new URLSearchParams({
    parola: $('s1').value, anahtar: secret, kod: $('scode').value, hedef: $('starget').value, eski: $('sold').value, eskianahtar: $('soldkey').value})});
  if (!r.ok) { $('serr').textContent = await r.text(); return; }
  const done = await r.json();
  if (done.kodlar) await showCodes(done.kodlar);
  $('setup').reset(); history.replaceState(null, '', '/'); sessionStorage.removeItem('setup2fa'); show('resources'); await refresh();
  $('loginerr').textContent = done.uyari || 'Kurulum tamam. Telefonda yeni bir kod belirince giriş yap.';
};
async function prefs() {
  const r = await fetch('/api/ayarlar');
  if (!r.ok) return;
  const a = await r.json();
  const line = (label, text, fn) => el('div', 'pref', el('span', '', label), button(text, fn));
  const rows = [
    line('Panel parolası', 'Değiştir', () => secure('parola', 'Parolayı değiştir', [['yeni', 'Yeni parola (en az 8)', '', 'password'], ['yeni2', 'Yeni parola tekrar', '', 'password']])),
    line('İki adımlı giriş: ' + (a.totp ? 'açık' : 'kapalı'), a.totp ? 'Telefonu değiştir' : 'Kur', enable2fa),
    line('Kurtarma kodları: ' + a.kurtarma + ' kullanılmamış', 'Yenilerini üret', () => secure('kurtarma-yenile', 'Eski kodlar geçersiz olacak')),
    line('Sistem terminali (root): ' + (a.terminal ? 'açık' : 'kapalı'), a.terminal ? 'Kapat' : 'Aç', () => !a.totp && !a.terminal ? needTOTP() : secure(a.terminal ? 'terminal-kapat' : 'terminal-ac', 'Sistem terminali')),
    line('Dış yedek klasörü: ' + (a.hedef || 'yok'), 'Ayarla', () => secure('dis-hedef', 'Dış yedek hedefi', [['yeni', 'Klasör (boş: kapat)', a.hedef]])),
    line('Yedek sınırı (MB): yerel ' + (a.sinir || 'sınırsız') + ', dış ' + (a.disSinir || 'sınırsız'), 'Ayarla', () => secure('sinir', 'Sınır aşılınca en eski yedekler silinir', [['yeni', 'Yerel sınır MB (0: sınırsız)', a.sinir, 'number'], ['dis', 'Dış sınır MB (0: sınırsız)', a.disSinir, 'number']])),
    line('Günlük yedek saati ' + a.saat + ' · saklanan: son ' + a.saklama[0] + ', ' + a.saklama[1] + ' gün, ' + a.saklama[2] + ' hafta, ' + a.saklama[3] + ' ay', 'Ayarla', () => secure('plan', 'Yedek planı', [
      ['saat', 'Günlük yedek saati', a.saat, 'time'], ['son', 'Her zaman tutulan son yedek sayısı', a.saklama[0], 'number'], ['gun', 'Günlük (gün)', a.saklama[1], 'number'], ['hafta', 'Haftalık (hafta)', a.saklama[2], 'number'], ['ay', 'Aylık (ay)', a.saklama[3], 'number']])),
    line('Ağdan erişim: ' + (a.ag.Open ? 'açık (' + (a.ag.Allow || []).join(', ') + ')' : 'kapalı, yalnızca bu bilgisayar'), 'Ayarla', () => secure('ag', 'Ağ erişimi (senin adresin: ' + a.adresim + ')', [
      ['acik', 'Ağdan erişime aç', a.ag.Open, 'checkbox'], ['izinli', 'İzinli adresler (örn. 192.168.1.20, 192.168.1.0/24)', (a.ag.Allow || []).join(', ')],
      ['alan', 'Panel alan adı, 443 portunda (isteğe bağlı)', a.ag.Domain], ['terminal', 'Sistem terminali ağdan da kullanılsın (önerilmez)', a.ag.Terminal, 'checkbox']])),
    el('p', 'muted', 'Başka bilgisayardan https://SUNUCU-ADRESİ:8443. Sertifika uyarısında parmak izini karşılaştır: ' + a.parmak),
    line('Yedek kurtarma anahtarı', 'Göster', () => secure('anahtar', 'Kurtarma anahtarı')),
    line('Eski sunucunun yedekleri', 'İçe aktar', () => secure('ice-aktar', 'Yedek deposunu içe aktar', [['yeni', 'Depo klasörü', ''], ['anahtar', 'Kurtarma anahtarı', '', 'password']])),
    line('Let’s Encrypt: ' + (a.eposta || 'kapalı'), 'Ayarla', () => secure('letsencrypt', 'Let’s Encrypt', [['yeni', 'E-posta (boş: kapat)', a.eposta]]))];
  const group = (id, list) => $(id).replaceChildren(...list.map(i => rows[i]));
  group('set-guvenlik', [0, 1, 2, 3]);
  group('set-yedek', [4, 5, 6, 9, 10]);
  group('set-ag', [7, 8, 11]);
}
async function secure(islem, title, fields = [], extra = {}) {
  const totp = (await (await fetch('/api/ayarlar')).json()).totp;
  const auth = [['parola', 'Şimdiki parola', '', 'password']];
  if (totp) auth.push(['kod', 'Doğrulama kodu (yeni) veya kurtarma kodu', '']);
  const v = await ask(title, 'Onaylamak için kimliğini doğrula.', 'Onayla', [...fields, ...auth]);
  $('dq').replaceChildren();
  if (!v) return;
  if ('yeni2' in v && v.yeni !== v.yeni2) { toast('Yeni parolalar aynı değil, hiçbir şey değişmedi', true); return; }
  if (islem === 'plan') v.yeni = [v.son, v.gun, v.hafta, v.ay].join(',');
  const r = await fetch('/api/guvenlik', {method: 'POST', body: new URLSearchParams({islem, ...extra, ...v})});
  const text = await r.text();
  if (r.ok && (islem === '2fa-ac' || islem === 'kurtarma-yenile')) await showCodes(text.split('\n'));
  else if (r.ok && islem === 'anahtar') {
    if (await ask('Kurtarma anahtarı', 'Bunu bu sunucunun DIŞINDA güvenli bir yerde sakla: ' + text, 'Dosya olarak indir')) {
      const link = el('a');
      link.href = URL.createObjectURL(new Blob(['Kutu yedek kurtarma anahtarı\n' + text + '\n\nYeni sunucuda: Ayarlar > Eski sunucunun yedekleri > İçe aktar\n']));
      link.download = 'kutu-kurtarma-anahtari.txt'; link.click(); URL.revokeObjectURL(link.href);
    }
  }
  else toast(r.ok ? 'Kaydedildi' : text, !r.ok);
  prefs(); notifyPage(); await refresh(); hostInfo();
  if (r.ok && !$('login').hidden) $('loginerr').textContent = 'Kaydedildi. Güvenlik için yeniden giriş yap (yeni bir kod bekle).';
}
function enable2fa() {
  const s = newSecret();
  drawQR($('dq'), s); $('dq').append(el('code', '', s));
  secure('2fa-ac', 'QR kodu okut', [['yenikod', 'Uygulamanın gösterdiği kod', '']], {yeni: s});
}
// Gösterge paneli: sistem ya da seçilen uygulama
var dashAt = 0, range = '24s', picked_app = '', dashData;
async function dash() {
  dashAt = Date.now();
  const r = await fetch('/api/panel?aralik=' + range);
  if (!r.ok) return;
  dashData = await r.json();
  drawDash();
}
function drawDash() {
  const d = dashData, app = d.uygulamalar.includes(picked_app) ? picked_app : '';
  const gb = n => (n / 1073741824).toFixed(1) + ' GB', pc = n => '%' + (n < 10 ? n.toFixed(1) : Math.round(n));
  const appNow = (d.simdi.uyg || {})[app] || {cpu: 0, ram: 0, rx: 0, tx: 0};
  const list = app
    ? [[app + ' işlemci', appNow.cpu, 'sunucunun payı', s => (s.uyg?.[app]?.cpu) || 0], [app + ' RAM', 100 * appNow.ram / d.ramToplam, gb(appNow.ram), s => 100 * (s.uyg?.[app]?.ram || 0) / d.ramToplam]]
    : [['İşlemci', d.simdi.cpu, d.cekirdek + ' çekirdek', s => s.cpu], ['RAM', 100 * d.ramKullanilan / d.ramToplam, gb(d.ramKullanilan) + ' / ' + gb(d.ramToplam), s => s.ram], ['Disk', d.diskYuzde, gb(d.diskKullanilan) + ' / ' + gb(d.diskToplam), s => s.disk]];
  const net = app ? appNow : d.simdi, from = s => app ? s.uyg?.[app] || {} : s;
  $('charts').replaceChildren(
    ...list.map(([title, now, note, get]) => chart(title, pc(now), note, d, [get], now >= 80, pc, 100)),
    chart(app ? app + ' ağ' : 'Ağ', speed((net.rx || 0) + (net.tx || 0)), '↓ ' + speed(net.rx || 0) + '  ↑ ' + speed(net.tx || 0) + ' (kesikli)', d, [s => from(s).rx || 0, s => from(s).tx || 0], false, speed));
  const head = el('tr');
  head.append(...['Uygulama', 'İşlemci', 'RAM', 'Ağ ↓ / ↑', 'Disk'].map(t => el('th', '', t)));
  const bar = (share, text) => { const p = el('progress'); p.max = 100; p.value = share; return el('td', '', el('span', '', text), p); };
  const uses = d.uygulamalar.map(n => [n, (d.simdi.uyg || {})[n] || {cpu: 0, ram: 0}]).sort((a, b) => b[1].ram - a[1].ram);
  $('usage').replaceChildren(head, ...uses.map(([name, u]) => {
    const b = button(name, () => { picked_app = picked_app === name ? '' : name; drawDash(); });
    b.setAttribute('aria-pressed', name === app);
    const tr = el('tr');
    tr.append(el('td', '', b), bar(u.cpu, pc(u.cpu)), bar(100 * u.ram / d.ramToplam, size(u.ram)), el('td', '', speed(u.rx || 0) + ' / ' + speed(u.tx || 0)), el('td', '', d.diskler?.[name] === undefined ? 'ölçülüyor' : size(d.diskler[name])));
    return tr;
  }));
  $('usage').hidden = !uses.length;
}
function svg(tag, attrs) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  return e;
}
const speed = n => n >= 1e6 ? (n / 1e6).toFixed(1) + ' MB/s' : n >= 1e3 ? (n / 1e3).toFixed(0) + ' KB/s' : Math.round(n) + ' B/s';
// gets: çizilecek seriler (ikincisi kesikli). max verilmezse ölçek veriden hesaplanır.
// Sunucunun kapalı olduğu aralıkta çizgi kesilir.
function chart(title, value, note, d, gets, high, fmt, max) {
  const top = max || Math.max(1000, ...d.gecmis.flatMap(s => gets.map(get => get(s)))) * 1.1;
  const end = Date.now() / 1000, start = end - d.aralik, x = t => Math.max(0, 300 * (t - start) / d.aralik), y = v => 100 - Math.min(100, 100 * v / top);
  const g = svg('svg', {viewBox: '0 0 300 100', preserveAspectRatio: 'none', role: 'img', 'aria-label': title + ' geçmişi'});
  for (const v of [25, 50, 75]) g.append(svg('line', {x1: 0, x2: 300, y1: v, y2: v, class: 'grid'}));
  gets.forEach((get, n) => {
    const parts = [];
    d.gecmis.forEach((s, i) => {
      if (!i || s.t - d.gecmis[i - 1].t > d.adim * 2.5 + (d.aralik > 86400 ? 1800 : 0)) parts.push([]);
      parts.at(-1).push([x(s.t), y(get(s))]);
    });
    for (const p of parts) {
      const line = p.map(q => q.join(',')).join(' ');
      if (!n) g.append(svg('polygon', {points: p[0][0] + ',100 ' + line + ' ' + p.at(-1)[0] + ',100', class: 'area'}));
      g.append(svg('polyline', {points: line, class: n ? 'line alt' : 'line'}));
    }
  });
  const tip = el('small', 'muted', d.gecmis.length < 2 ? 'Geçmiş birikiyor' : note);
  g.onpointermove = e => {
    const box = g.getBoundingClientRect(), t = start + d.aralik * (e.clientX - box.left) / box.width;
    const s = d.gecmis.reduce((a, b) => Math.abs(b.t - t) < Math.abs(a.t - t) ? b : a, d.gecmis[0]);
    if (s) tip.textContent = new Date(s.t * 1000).toLocaleString('tr-TR', {day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit'}) + ': ' + gets.map((get, n) => (gets.length > 1 ? '↓↑'[n] + ' ' : '') + fmt(get(s))).join('  ');
  };
  g.onpointerleave = () => { tip.textContent = note; };
  return el('figure', high ? 'high' : '', el('figcaption', '', el('span', '', title), el('b', '', value)), g, tip);
}
for (const b of document.querySelectorAll('[data-range]')) b.onclick = () => {
  range = b.dataset.range;
  for (const o of document.querySelectorAll('[data-range]')) o.setAttribute('aria-pressed', o === b);
  dash();
};

refresh();

// Arka plan ayrıntılarını gizler, Podman uyarısını anlaşılır yazar
function tidy(text) {
  return text.split('\n')
    .filter(l => !/^([0-9a-f]{64}|kutu-[\w.-]+|Snapshotting .*|Created snapshot .*|(Running|Finished) (quick|full) maintenance.*|Compacting .*|Advancing epoch.*)$/.test(l))
    .map(l => l.includes('level=warning msg="StopSignal') ? 'UYARI: ' + (l.match(/container (\S+) in/)?.[1] || 'uygulama') + ' süresinde kapanmadı ve ZORLA durduruldu. Veritabanıysa verisini denetle.' : l)
    .join('\n');
}
async function needTOTP() {
  if (await ask('Önce iki adımlı giriş', 'Sistem terminali sunucuda tam yetki verir. Açmadan önce iki adımlı girişi kurman gerekiyor.', 'İki adımlı girişi kur')) enable2fa();
}
async function hostInfo() {
  const r = await fetch('/api/ayarlar');
  if (!r.ok) return;
  const a = await r.json();
  $('host').hidden = true;
  const [text, label, fn] = !a.totp
    ? ['Sistem terminali kapalı. Önce iki adımlı girişi kurmalısın.', 'İki adımlı girişi kur', enable2fa]
    : !a.terminal
      ? ['Sistem terminali kapalı.', 'Sistem terminalini etkinleştir', () => secure('terminal-ac', 'Sistem terminalini etkinleştir')]
      : ['Sistem terminali etkin. Her açılışta parola ve yeni kod istenir.', 'Root terminali aç', () => { $('host').hidden = !$('host').hidden; }];
  $('hostbox').replaceChildren(el('p', 'muted', text), button(label, fn));
}
const size = n => n >= 1e9 ? (n / 1e9).toFixed(1) + ' GB' : (n / 1e6).toFixed(1) + ' MB';
let measuring = false;
async function stats() {
  if (measuring) return;
  measuring = true;
  statsAt = Date.now();
  try {
    const r = await fetch('/api/kaynak');
    if (!r.ok) return;
    const s = await r.json();
    const meter = (label, value) => { const p = el('progress'); p.max = 100; p.value = value; return el('div', '', el('span', '', label), p); };
    $('meters').replaceChildren(
      meter('İşlemci %' + s.cpu.toFixed(1), s.cpu),
      meter('RAM ' + size(s.ramUsed) + ' / ' + size(s.ramTotal), 100 * s.ramUsed / s.ramTotal),
      meter('Disk ' + size(s.diskUsed) + ' / ' + size(s.diskTotal) + ' (%' + s.diskPct + ')', s.diskPct));
    const head = row('Konteyner', 'İşlemci · RAM'); head.cells[2].textContent = 'Konteyner diski';
    $('boxes').replaceChildren(head, ...s.boxes.sort((a, b) => a.Name.localeCompare(b.Name)).map(b => {
      const tr = row(b.Name, b.CPU ? b.CPU + ' · ' + b.RAM : 'çalışmıyor'); tr.cells[2].textContent = b.Disk; return tr;
    }), ...Object.entries(s.data).map(([app, n]) => row(app + ' veri klasörleri', size(n))));
  } finally { measuring = false; }
}

function mark(id, ok, text) { $(id).className = ok ? 'yes' : 'no'; $(id).textContent = (ok ? '✔ ' : '✖ ') + text; return ok; }
function checkPass() {
  const n = new TextEncoder().encode($('s1').value).length;
  if (n < 8 || n > 72) return mark('pst', false, n < 8 ? 'Parola en az 8 karakter olmalı' : 'Parola çok uzun');
  if ($('s1').value !== $('s2').value) return mark('pst', false, 'Parolalar eşleşmiyor');
  return mark('pst', true, 'Parola uygun ve eşleşiyor');
}
async function testTarget() {
  const hedef = $('starget').value;
  if (!hedef) { $('tst').textContent = ''; return true; }
  const r = await fetch('/api/kurulum-test', {method: 'POST', body: new URLSearchParams({hedef})});
  return mark('tst', r.ok, r.ok ? 'Klasöre yazılabiliyor' : await r.text());
}
$('s1').oninput = $('s2').oninput = () => { checkPass(); $('step2').hidden = true; $('snext').hidden = false; };
$('starget').oninput = () => { $('tst').textContent = ''; $('step2').hidden = true; $('snext').hidden = false; };
$('stest').onclick = testTarget;
$('snext').onclick = async () => {
  if (checkPass() && await testTarget() && await testOld()) { $('step2').hidden = false; $('snext').hidden = true; }
};

// Canlı log
let logAbort, logText = '';
function paintLog() {
  const q = $('logq').value.toLocaleLowerCase('tr'), v = $('logview');
  const bottom = v.scrollHeight - v.scrollTop - v.clientHeight < 40;
  v.textContent = q ? logText.split('\n').filter(l => l.toLocaleLowerCase('tr').includes(q)).join('\n') : logText;
  if (bottom) v.scrollTop = v.scrollHeight;
}
function stopLog() {
  if (logAbort) logAbort.abort();
  logAbort = null; logText = ''; $('logbox').hidden = true; $('logview').textContent = ''; $('logq').value = '';
}
async function liveLog(name) {
  stopLog();
  const abort = logAbort = new AbortController();
  $('logbox').hidden = false; $('logname').textContent = name;
  $('logdl').href = '/api/log?indir=1&ad=' + encodeURIComponent(name);
  try {
    const r = await fetch('/api/log?ad=' + encodeURIComponent(name), {signal: abort.signal});
    const reader = r.body.getReader(), dec = new TextDecoder();
    for (;;) {
      const {done, value} = await reader.read();
      if (done || abort !== logAbort) break;
      logText = (logText + dec.decode(value, {stream: true})).slice(-500000);
      paintLog();
    }
    if (abort === logAbort) { logText += '\n[akış bitti: konteyner durmuş olabilir]'; paintLog(); }
  } catch (e) {
    if (abort === logAbort) { logText += '\n[bağlantı kesildi]'; paintLog(); }
  }
}
$('logq').oninput = paintLog;
$('logclose').onclick = stopLog;

async function notices() {
  const r = await fetch('/api/bildirimler');
  if (!r.ok) return;
  const list = await r.json() || [];
  $('notices').replaceChildren(...(list.length ? list.map(n => {
    const tr = row(new Date(n.zaman).toLocaleString('tr-TR'), n.konu);
    tr.cells[2].textContent = n.metin + ' (' + n.durum + ')';
    return tr;
  }) : [row('Henüz bildirim yok')]));
}
async function notifyPage() {
  const r = await fetch('/api/ayarlar');
  if (!r.ok) return;
  const b = (await r.json()).bildirim;
  const panel = (id, on, kanal, fields, clear) => {
    const items = [el('span', 'state', on ? 'Açık' : 'Kapalı'), button('Ayarla', () => secure('bildirim-' + kanal, 'Bildirim ayarı', fields))];
    if (on) items.push(button('Deneme gönder', async () => {
      const t = await fetch('/api/bildirim-test?kanal=' + kanal, {method: 'POST'});
      toast(t.ok ? 'Gönderildi' : await t.text(), !t.ok);
    }), button('Kapat', () => secure('bildirim-' + kanal, 'Bu kanalı kapat', [], clear)));
    $(id).className = 'actions ' + (on ? 'ok' : 'off');
    $(id).replaceChildren(...items);
  };
  panel('nweb', b.webhook, 'webhook', [['webhook', 'Webhook adresi', '']], {webhook: '-'});
  panel('nmail', !!b.sunucu, 'eposta', [['sunucu', 'Sunucu:587', b.sunucu], ['kullanici', 'Gönderen e-posta', b.kullanici], ['sifre', 'Uygulama parolası (boş: değişmez)', '', 'password'], ['alici', 'Alıcı e-posta', b.alici]], {sunucu: '', kullanici: '', alici: '', sifre: '-'});
}
$('verify').onclick = () => stream('/api/dogrula', new URLSearchParams(), 'Yedek doğrulama');

let checked2fa = false;
// Eksik güvenlik adımını her sayfada gösterir
async function need2fa() {
  const r = await fetch('/api/ayarlar');
  if (!r.ok) return;
  const a = await r.json();
  $('need').hidden = a.totp && a.kurtarma > 0;
  if ($('need').hidden) return;
  $('need').replaceChildren(...(!a.totp
    ? [el('p', '', 'Kutu’yu kullanmak için iki adımlı girişi kurman gerekiyor.'), button('Şimdi kur', enable2fa)]
    : [el('p', '', 'Kurtarma kodun yok. Telefonunu kaybedersen giremezsin.'), button('Kodları üret', () => secure('kurtarma-yenile', 'Kurtarma kodları'))]));
}
async function showCodes(codes) {
  const text = codes.join('\n');
  $('dq').replaceChildren(el('pre', '', text));
  const save = await ask('Kurtarma kodların', 'Her kod bir kez çalışır ve bir daha gösterilmez. Telefondan ayrı bir yerde sakla.', 'Dosya olarak indir');
  $('dq').replaceChildren();
  if (!save) return;
  const a = el('a');
  a.href = URL.createObjectURL(new Blob(['Kutu kurtarma kodları (her biri bir kez)\n' + text + '\n']));
  a.download = 'kutu-kurtarma-kodlari.txt'; a.click(); URL.revokeObjectURL(a.href);
}

// Hassas işlemden önce: onay süresi dolmuşsa parola ve kod sorar
async function verified() {
  const r = await fetch('/api/onay');
  if (!r.ok) { refresh(); return false; }
  if (Number(await r.text()) > 0) return true;
  const v = await ask('Doğrulama kodu', 'Onay 5 dakika geçerli olur.', 'Doğrula', [codeField]);
  if (!v) return false;
  const p = await fetch('/api/onay', {method: 'POST', body: new URLSearchParams(v)});
  if (!p.ok) toast(await p.text(), true);
  return p.ok;
}

$('stopall').onclick = async () => {
  if (!await strong('Tüm uygulamalar durdurulacak', 'Veritabanlarının düzgün kapanması birkaç dakika sürebilir.', 'Güvenle durdur')) return;
  await stream('/api/kapat', new URLSearchParams(), 'Güvenli durdurma');
};
$('startall').onclick = () => stream('/api/ac', new URLSearchParams(), 'Başlatma');

async function testOld() {
  const hedef = $('sold').value, anahtar = $('soldkey').value.trim();
  if (!hedef && !anahtar) { $('ost').textContent = ''; return true; }
  if (!hedef || !anahtar) return mark('ost', false, 'Klasör ve anahtar birlikte gerekli');
  const r = await fetch('/api/kurulum-test', {method: 'POST', body: new URLSearchParams({hedef, anahtar})});
  return mark('ost', r.ok, r.ok ? 'Yedek açıldı' : await r.text());
}
$('otest').onclick = testOld;
$('sold').oninput = $('soldkey').oninput = () => { $('ost').textContent = ''; $('step2').hidden = true; $('snext').hidden = false; };
$('restoreall').onclick = async () => {
  if (!await strong('Yedekteki uygulamalar kurulsun mu? Emin misin?', 'Kurulu olmayan her uygulama son yedeğinden geri yüklenir ve çalışmaya başlar. Uzun sürebilir.', 'Geri yükle')) return;
  await stream('/api/kurtar', new URLSearchParams(), 'Yedekten kurtarma');
};
// WordPress: hatalı girişte pencere yazılanlarla yeniden açılır
async function wordpress() {
  const fields = [['ad', 'Uygulama adı', 'wordpress'], ['port', 'Port', '8200', 'number'], ['alan', 'Alan adı (siteye gireceğin adres, örn. ornek.com)', ''],
    ['baslik', 'Site başlığı', ''], ['dil', 'Site dili', 'tr_TR'], ['kullanici', 'Yönetici kullanıcı adı', ''], ['eposta', 'Yönetici e-postası', '', 'email'],
    ['parola', 'Yönetici parolası (en az 12)', '', 'password'], ['parola2', 'Yönetici parolası tekrar', '', 'password'],
    ['dbparola', 'Veritabanı parolası (boş: rastgele)', '', 'password'], ['rootparola', 'Veritabanı root parolası (boş: rastgele)', '', 'password']];
  let v;
  for (;;) {
    v = await ask('WordPress kur', 'WordPress ve MariaDB birlikte kurulur. Siteye bir alan adıyla gireceksen (Cloudflare Tunnel dahil) alan adını yaz; boş bırakırsan site yalnızca localhost adresinde çalışır.', 'Kur', fields);
    if (!v) return;
    const bad = !v.baslik.trim() ? 'Site başlığı boş olamaz' : v.kullanici.length < 3 ? 'Yönetici adı en az 3 karakter olmalı'
      : !v.eposta.includes('@') ? 'E-posta adresi yazın' : v.parola.length < 12 ? 'Yönetici parolası en az 12 karakter olmalı'
      : v.parola !== v.parola2 ? 'Parolalar aynı değil'
      : [v.dbparola, v.rootparola].some(p => p && p.length < 12) ? 'Veritabanı parolaları en az 12 karakter olmalı' : '';
    if (!bad) break;
    toast(bad, true);
    for (const f of fields) f[2] = v[f[0]];
  }
  delete v.parola2;
  if (!await verified()) return;
  const r = await stream('/api/sablon', new URLSearchParams({tip: 'wordpress', ...v}), 'WordPress kurulumu');
  if (!r.ok) return;
  const domain = v.alan.trim().toLowerCase();
  const url = !domain ? 'http://localhost:' + v.port : (domain.endsWith('.localhost') ? 'http://' : 'https://') + domain;
  const links = [['Siteyi aç', url], ['Yönetim panelini aç', url + '/wp-admin/']].map(([text, href]) => {
    const a = el('a', '', text); a.href = href; a.target = '_blank'; a.rel = 'noopener'; return a;
  });
  $('out').append('\nİlk açılış bir dakika kadar sürebilir. ', links[0], ' · ', links[1]);
}

for (const b of document.querySelectorAll('[data-tpl]')) b.onclick = async () => {
  const tip = b.dataset.tpl, web = tip === 'nginx';
  if (tip === 'wordpress') return wordpress();
  const v = await ask(b.textContent + ' kur', web ? 'Sabit sürümlü nginx imajı kullanılır.' : 'Port dışarı açılmaz; diğer uygulamalar “bagli:” ile “db” adından ulaşır.', 'Kur',
    [['ad', 'Uygulama adı', tip === 'nginx' ? 'site' : tip], ...(web ? [['port', 'Port', '8100', 'number']] : [['parola', 'Veritabanı parolası (en az 12)', '', 'password'], ['parola2', 'Parola tekrar', '', 'password']])]);
  if (!v) return;
  if (!web && v.parola !== v.parola2) { toast('Parolalar aynı değil', true); return; }
  if (await verified()) await stream('/api/sablon', new URLSearchParams({tip, ...v}), 'Şablon kurulumu');
};

// Zamanlanmış görevler
async function tasks(app) {
  const r = await fetch('/api/gorev?ad=' + app);
  if (!r.ok || app !== detail) return;
  const rows = (await r.json() || []).map(t => {
    const when = t.When.includes(':') ? 'her gün ' + t.When : t.When + ' dakikada bir';
    const ran = t.Status ? t.Status + ' · ' + new Date(t.Last).toLocaleString('tr-TR') : 'henüz çalışmadı';
    const tr = row(t.Box + ': ' + t.Cmd, when + ' · ' + ran);
    tr.cells[2].append(
      button('Çıktı', () => { $('out').textContent = t.Output || 'Çıktı yok'; $('out').scrollIntoView({block: 'nearest'}); }),
      button('Şimdi çalıştır', () => changeTask(app, {islem: 'calistir', id: t.ID})),
      button('Sil', async () => { if (await ask('Görev silinsin mi?', t.Cmd, 'Sil')) changeTask(app, {islem: 'sil', id: t.ID}); }));
    return tr;
  });
  $('tasks').replaceChildren(...(rows.length ? rows : [row('Görev yok')]));
}
async function changeTask(app, fields) {
  if (fields.islem === 'sil' ? !await verified() : !await strong('Görev komutu onaylansın mı?', 'Komut konteynerin içinde çalışır ve veriyi değiştirebilir veya silebilir.', 'Onayla')) return;
  const r = await fetch('/api/gorev', {method: 'POST', body: new URLSearchParams({ad: app, ...fields})});
  const text = await r.text();
  toast(r.ok ? text || 'Kaydedildi' : text, !r.ok);
  tasks(app);
  if (fields.islem === 'calistir') setTimeout(() => tasks(app), 4000);
}
async function addTask(app, box) {
  const v = await ask(box + ' için görev', 'Komut konteynerin içinde çalışır, en fazla 10 dakika sürer.', 'Ekle',
    [['komut', 'Komut', ''], ['zaman', 'Saat (03:00) ya da kaç dakikada bir (en az 5)', '03:00']]);
  if (v) changeTask(app, {islem: 'ekle', kutu: box, ...v});
}
$('tasks').after(button('Listeyi yenile', () => tasks(detail)));

// Sağlık: eksikler önce, her birinin yanında varsa çözüm düğmesi
async function health() {
  const r = await fetch('/api/saglik');
  if (!r.ok) return;
  const list = (await r.json() || []).sort((a, b) => a.iyi - b.iyi);
  $('saglik').replaceChildren(...list.map(f => {
    const tr = row((f.iyi ? '✔ ' : '✖ ') + f.ad, f.ayrinti);
    const label = {yedekle: 'Yedekle', 'yeniden-kur': 'Yeniden kur', dogrula: 'Doğrula'}[f.islem];
    if (label) tr.cells[2].append(button(label, async () => {
      if (f.islem === 'dogrula') await stream('/api/dogrula', new URLSearchParams(), 'Yedek doğrulama');
      else await cmd(f.islem, f.app);
      health();
    }));
    return tr;
  }));
}
$('healthbtn').onclick = health;
