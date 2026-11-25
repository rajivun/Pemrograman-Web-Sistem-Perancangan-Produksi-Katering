// Jika halaman dipulihkan dari cache bfcache (tombol Back), muat ulang agar server memeriksa session.
window.addEventListener('pageshow', function (e) {
  if (e.persisted) { window.location.reload(); }
});
// Konfirmasi sebelum aksi berisiko: <form data-confirm="pesan">
document.addEventListener('submit', function (e) {
  var msg = e.target && e.target.getAttribute && e.target.getAttribute('data-confirm');
  if (msg && !window.confirm(msg)) { e.preventDefault(); }
});
// Tombol cetak: <button data-print>
document.addEventListener('click', function (e) {
  var el = e.target.closest ? e.target.closest('[data-print]') : null;
  if (el) { e.preventDefault(); window.print(); }
});
