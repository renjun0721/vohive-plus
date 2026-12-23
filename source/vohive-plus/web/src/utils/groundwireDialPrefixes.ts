// Personal Groundwire dial routes, keyed by stable device ID (not card name).
// Keep in sync when changing /etc/vohive-groundwire/config.json dial_routes.
export const groundwireDialPrefixes: Readonly<Record<string, string>> = Object.freeze({"pcsc-ak9563":"*3*","黑色ec20":"*4*","白色ec20":"*2*","wwan1":"*5*","ec25":"*1*"})
