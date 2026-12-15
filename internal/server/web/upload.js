// /u/<secret>: add photos to one entry through an upload link (no sign-in; the link is the key)
(() => {
  const box = document.getElementById('up');
  const input = document.getElementById('up-file');
  if (!box || !input) return;
  const grid = document.getElementById('up-photos');
  const leftEl = document.getElementById('up-left');
  const pick = document.querySelector('.up-pick');
  const say = (txt) => { leftEl.textContent = txt; };
  const upload = (file) => new Promise((resolve) => {
    const tile = document.createElement('div');
    tile.className = 'uploading';
    const img = document.createElement('img');
    img.src = URL.createObjectURL(file);
    img.alt = '';
    const bar = document.createElement('div');
    bar.className = 'up-bar';
    const fill = document.createElement('i');
    bar.append(fill);
    tile.append(img, bar);
    grid.append(tile);
    const fd = new FormData();
    fd.append('photo', file);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', location.pathname);
    xhr.upload.onprogress = (ev) => { if (ev.lengthComputable) fill.style.width = Math.round(ev.loaded / ev.total * 100) + '%'; };
    xhr.onload = () => {
      let r = {};
      try { r = JSON.parse(xhr.responseText); } catch (_) { /* keep empty */ }
      if (xhr.status === 200) {
        tile.className = 'up-done';
        bar.remove();
        tile.title = box.dataset.done;
        say(box.dataset.done + ' · ' + box.dataset.leftText.replace('%d', r.left));
        if (!r.left) { pick.hidden = true; }
      } else if (xhr.status === 410) {
        tile.remove();
        say(box.dataset.gone);
        pick.hidden = true;
      } else {
        tile.remove();
        say(box.dataset.fail + (r.error ? ': ' + r.error : ''));
      }
      resolve();
    };
    xhr.onerror = () => { tile.remove(); say(box.dataset.fail); resolve(); };
    xhr.send(fd);
  });
  input.addEventListener('change', async () => {
    const files = [...input.files];
    input.value = '';
    for (const f of files) await upload(f); // one after another: each counts against the link's limit
  });
})();
