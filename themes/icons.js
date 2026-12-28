const paths = {
  star: 'm12 2 3.1 6.4 7.1 1-5.1 5 .9 7.1-6-3.3-6.2 3.3 1.1-7.1-5.1-5 7.1-1z',
  download: 'M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5',
  down: 'm6 9 6 6 6-6',
  left: 'm15 6-6 6 6 6',
  right: 'm9 6 6 6-6 6',
  search: 'M17.5 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0ZM16 16l5.5 5.5',
  moon: 'M21 13A9 9 0 0 1 11 3a9 9 0 1 0 10 10Z',
  sun: 'M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0ZM12 1v2m0 18v2M1 12h2m18 0h2M4 4l1.5 1.5m13 13L20 20M4 20l1.5-1.5m13-13L20 4',
  layers: 'm12 2 10 5-10 5L2 7zM2 12l10 5 10-5M2 17l10 5 10-5',
  sort: 'M2 5h12M2 11h8m-8 6h4M18 5v15m-4-4 4 4 4-4',
  x: 'M5 5l14 14M19 5 5 19',
  plus: 'M12 4v16M4 12h16',
  check: 'm4 13 5 5L20 6',
  link: 'M9 15l6-6M7 10 4 13a5 5 0 0 0 7 7l3-3M10 7l3-3a5 5 0 0 1 7 7l-3 3',
  zoom: 'M17.5 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0ZM16 16l5.5 5.5M10 7v6m-3-3h6',
  expand: 'M8 3H3v5M16 3h5v5M3 16v5h5m8 0h5v-5',
  columns: 'M3 4h18v16H3zM12 4v16',
}

export function icon(name, node = document.createElement('i')) {
  node.dataset.icon = name
  node.innerHTML = '<svg aria-hidden="true" viewBox="0 0 24 24" class="' + name + '-icon"><path d="' + paths[name] + '"/></svg>'
  return node
}

for (const node of document.querySelectorAll('i[data-icon]')) icon(node.dataset.icon, node)
