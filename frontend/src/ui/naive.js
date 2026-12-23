// The panel exposes naive-ui globally as window.NaiveUI; the plugin SDK only
// externalizes vue/vue-router/pinia/axios/@gameap/ui, so naive controls must be
// read from that global instead of imported (importing naive-ui would bundle it).
export function naive() {
  return (typeof window !== 'undefined' && window.NaiveUI) || {}
}
