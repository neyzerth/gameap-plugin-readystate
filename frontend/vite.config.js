import { createPluginConfig } from '@gameap/plugin-sdk/vite'

// GameAP concatenates every plugin frontend bundle into one /plugins.js module.
// Each bundle is an ES module with minified top-level names, so two plugins can
// redeclare the same identifier and break the whole loader. Wrap this bundle in
// an IIFE so every internal binding is function-scoped; the only top-level
// binding is the plugin's globally unique exported name.
//
// Do NOT export default: two concatenated plugins using `export default`
// collide too ("Identifier '.default' has already been declared").
const wrapForConcatenation = {
    name: 'wrap-for-concatenation',
    generateBundle(_options, bundle) {
        for (const file of Object.values(bundle)) {
            if (file.type !== 'chunk' || !file.isEntry) continue
            const match = file.code.match(
                /\nexport\s*\{\s*([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)\s*\};?\s*$/,
            )
            if (!match) continue
            const [, local, exported] = match
            if (exported === 'default') {
                throw new Error('export a uniquely named plugin const instead of a default export')
            }
            const body = file.code.slice(0, match.index)
            file.code =
                `const ${exported} = (function() {\n${body}\nreturn ${local};\n})();\n` +
                `export { ${exported} };\n`
            file.map = null
        }
    },
}

const config = createPluginConfig({
    entry: 'src/index.ts',
    name: 'plugin',
    outDir: 'dist',
})
config.plugins = [...(config.plugins || []), wrapForConcatenation]

export default config
