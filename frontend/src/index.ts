import './styles.css'
import ReadyStateBlock from './ReadyStateBlock.vue'

export const readyStatePlugin = {
    id: 'readystate',
    name: 'Ready State',
    version: '0.1.0',
    apiVersion: '1.0',
    description: 'Tells whether a game server finished loading or is still booting, by watching the log the server already writes (Minecraft, Hytale, Sons of the Forest).',
    author: 'neyzerth',

    translations: {
        en: {
            title: 'Ready State',
        },
        es: {
            title: 'Estado de carga',
        },
    },

    slots: {
        'server-control-blocks': [
            {
                component: ReadyStateBlock,
                name: 'readystate',
                order: 10,
            },
        ],
    },
}
