export namespace browser {
	
	export class Caps {
	    screenSpoofing: boolean;
	    translate: boolean;
	    deviceMemory: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Caps(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.screenSpoofing = source["screenSpoofing"];
	        this.translate = source["translate"];
	        this.deviceMemory = source["deviceMemory"];
	    }
	}
	export class DownloadedKernel {
	    path: string;
	    version: string;
	    sha256: string;
	
	    static createFrom(source: any = {}) {
	        return new DownloadedKernel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.version = source["version"];
	        this.sha256 = source["sha256"];
	    }
	}
	export class FPStatus {
	    installed: boolean;
	    version: string;
	    path: string;
	    caps: Caps;
	    custom: boolean;
	    mayFreeze: boolean;
	    recommended: string;
	
	    static createFrom(source: any = {}) {
	        return new FPStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.version = source["version"];
	        this.path = source["path"];
	        this.caps = this.convertValues(source["caps"], Caps);
	        this.custom = source["custom"];
	        this.mayFreeze = source["mayFreeze"];
	        this.recommended = source["recommended"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KernelChoice {
	    kind: string;
	    path: string;
	    version: string;
	    size: number;
	    recommended: boolean;
	    tested: boolean;
	    caps: Caps;
	    present: boolean;
	    selected: boolean;
	    mayFreeze: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KernelChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.size = source["size"];
	        this.recommended = source["recommended"];
	        this.tested = source["tested"];
	        this.caps = this.convertValues(source["caps"], Caps);
	        this.present = source["present"];
	        this.selected = source["selected"];
	        this.mayFreeze = source["mayFreeze"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace fingerprint {
	
	export class Device {
	    id: string;
	    name: string;
	    osFamily: string;
	    uachPlatform: string;
	    platform: string;
	    platformVersion: string;
	    architecture: string;
	    bitness: string;
	    screenW: number;
	    screenH: number;
	    pixelRatio: number;
	    hwConcurrency: number;
	    deviceMemory: number;
	    maxTouchPoints: number;
	    webglVendor: string;
	    webglRenderer: string;
	    mobile: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Device(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.osFamily = source["osFamily"];
	        this.uachPlatform = source["uachPlatform"];
	        this.platform = source["platform"];
	        this.platformVersion = source["platformVersion"];
	        this.architecture = source["architecture"];
	        this.bitness = source["bitness"];
	        this.screenW = source["screenW"];
	        this.screenH = source["screenH"];
	        this.pixelRatio = source["pixelRatio"];
	        this.hwConcurrency = source["hwConcurrency"];
	        this.deviceMemory = source["deviceMemory"];
	        this.maxTouchPoints = source["maxTouchPoints"];
	        this.webglVendor = source["webglVendor"];
	        this.webglRenderer = source["webglRenderer"];
	        this.mobile = source["mobile"];
	    }
	}
	export class DeviceBundle {
	    id: string;
	    name: string;
	    osFamily: string;
	    uachPlatform: string;
	    platform: string;
	    platformVersion: string;
	    architecture: string;
	    bitness: string;
	    screenW: number;
	    screenH: number;
	    pixelRatio: number;
	    hwConcurrency: number;
	    deviceMemory: number;
	    maxTouchPoints: number;
	    webglVendor: string;
	    webglRenderer: string;
	    mobile: boolean;
	    userAgent: string;
	
	    static createFrom(source: any = {}) {
	        return new DeviceBundle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.osFamily = source["osFamily"];
	        this.uachPlatform = source["uachPlatform"];
	        this.platform = source["platform"];
	        this.platformVersion = source["platformVersion"];
	        this.architecture = source["architecture"];
	        this.bitness = source["bitness"];
	        this.screenW = source["screenW"];
	        this.screenH = source["screenH"];
	        this.pixelRatio = source["pixelRatio"];
	        this.hwConcurrency = source["hwConcurrency"];
	        this.deviceMemory = source["deviceMemory"];
	        this.maxTouchPoints = source["maxTouchPoints"];
	        this.webglVendor = source["webglVendor"];
	        this.webglRenderer = source["webglRenderer"];
	        this.mobile = source["mobile"];
	        this.userAgent = source["userAgent"];
	    }
	}
	export class HostEnv {
	    screenW: number;
	    screenH: number;
	    hwConcurrency: number;
	    deviceMemory: number;
	    pixelRatio: number;
	    language: string;
	    timezone: string;
	
	    static createFrom(source: any = {}) {
	        return new HostEnv(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.screenW = source["screenW"];
	        this.screenH = source["screenH"];
	        this.hwConcurrency = source["hwConcurrency"];
	        this.deviceMemory = source["deviceMemory"];
	        this.pixelRatio = source["pixelRatio"];
	        this.language = source["language"];
	        this.timezone = source["timezone"];
	    }
	}
	export class PlatformBundle {
	    platform: string;
	    userAgent: string;
	    platformVersion: string;
	    architecture: string;
	    bitness: string;
	    webglVendor: string;
	    webglRenderer: string;
	    mobile: boolean;
	    maxTouchPoints: number;
	    pixelRatio: number;
	
	    static createFrom(source: any = {}) {
	        return new PlatformBundle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platform = source["platform"];
	        this.userAgent = source["userAgent"];
	        this.platformVersion = source["platformVersion"];
	        this.architecture = source["architecture"];
	        this.bitness = source["bitness"];
	        this.webglVendor = source["webglVendor"];
	        this.webglRenderer = source["webglRenderer"];
	        this.mobile = source["mobile"];
	        this.maxTouchPoints = source["maxTouchPoints"];
	        this.pixelRatio = source["pixelRatio"];
	    }
	}

}

export namespace main {
	
	export class AppSettings {
	    passwordEnabled: boolean;
	    logEnabled: boolean;
	    lockWindowSize: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.passwordEnabled = source["passwordEnabled"];
	        this.logEnabled = source["logEnabled"];
	        this.lockWindowSize = source["lockWindowSize"];
	    }
	}
	export class BulkImportResult {
	    added: number;
	    skipped: number;
	
	    static createFrom(source: any = {}) {
	        return new BulkImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.skipped = source["skipped"];
	    }
	}
	export class DeleteResult {
	    deleted: number;
	    dataRemoved: number;
	    dataKept: number;
	
	    static createFrom(source: any = {}) {
	        return new DeleteResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deleted = source["deleted"];
	        this.dataRemoved = source["dataRemoved"];
	        this.dataKept = source["dataKept"];
	    }
	}
	export class LangDefaults {
	    language: string;
	    languages: string[];
	    locale: string;
	    timezone: string;
	
	    static createFrom(source: any = {}) {
	        return new LangDefaults(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.language = source["language"];
	        this.languages = source["languages"];
	        this.locale = source["locale"];
	        this.timezone = source["timezone"];
	    }
	}
	export class MigrateResult {
	    imported: number;
	    keysRestored: number;
	    keysMissing: number;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new MigrateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.imported = source["imported"];
	        this.keysRestored = source["keysRestored"];
	        this.keysMissing = source["keysMissing"];
	        this.path = source["path"];
	    }
	}
	export class ProxyTestResult {
	    ok: boolean;
	    ip: string;
	    country: string;
	    city: string;
	    ms: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ProxyTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.ip = source["ip"];
	        this.country = source["country"];
	        this.city = source["city"];
	        this.ms = source["ms"];
	        this.error = source["error"];
	    }
	}
	export class ProxyUpdateResult {
	    proxy?: model.Proxy;
	    synced: number;
	    running: number;
	
	    static createFrom(source: any = {}) {
	        return new ProxyUpdateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proxy = this.convertValues(source["proxy"], model.Proxy);
	        this.synced = source["synced"];
	        this.running = source["running"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace model {
	
	export class Profile {
	    id: string;
	    name: string;
	    userAgent: string;
	    platform: string;
	    language: string;
	    languages: string[];
	    timezone: string;
	    locale: string;
	    screenW: number;
	    screenH: number;
	    hwConcurrency: number;
	    deviceMemory: number;
	    webglVendor: string;
	    webglRenderer: string;
	    spoofingOff: string[];
	    proxy: string;
	    userDataDir: string;
	    startUrl: string;
	    restoreTabs: boolean;
	    browserVersion: string;
	    browserFullVersion: string;
	    uachPlatform: string;
	    platformVersion: string;
	    architecture: string;
	    bitness: string;
	    mobile: boolean;
	    vendor: string;
	    maxTouchPoints: number;
	    pixelRatio: number;
	    colorDepth: number;
	    doNotTrack: string;
	    pdfViewerEnabled: boolean;
	    webrtcMode: string;
	    gpuMode: string;
	    sortOrder: number;
	    tags: string[];
	    lastLaunched: number;
	    launchCount: number;
	    notes: string;
	    username: string;
	    password: string;
	    twoFa: string;
	    group: string;
	    lockHash?: string;
	    lockSalt?: string;
	    hidden?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.userAgent = source["userAgent"];
	        this.platform = source["platform"];
	        this.language = source["language"];
	        this.languages = source["languages"];
	        this.timezone = source["timezone"];
	        this.locale = source["locale"];
	        this.screenW = source["screenW"];
	        this.screenH = source["screenH"];
	        this.hwConcurrency = source["hwConcurrency"];
	        this.deviceMemory = source["deviceMemory"];
	        this.webglVendor = source["webglVendor"];
	        this.webglRenderer = source["webglRenderer"];
	        this.spoofingOff = source["spoofingOff"];
	        this.proxy = source["proxy"];
	        this.userDataDir = source["userDataDir"];
	        this.startUrl = source["startUrl"];
	        this.restoreTabs = source["restoreTabs"];
	        this.browserVersion = source["browserVersion"];
	        this.browserFullVersion = source["browserFullVersion"];
	        this.uachPlatform = source["uachPlatform"];
	        this.platformVersion = source["platformVersion"];
	        this.architecture = source["architecture"];
	        this.bitness = source["bitness"];
	        this.mobile = source["mobile"];
	        this.vendor = source["vendor"];
	        this.maxTouchPoints = source["maxTouchPoints"];
	        this.pixelRatio = source["pixelRatio"];
	        this.colorDepth = source["colorDepth"];
	        this.doNotTrack = source["doNotTrack"];
	        this.pdfViewerEnabled = source["pdfViewerEnabled"];
	        this.webrtcMode = source["webrtcMode"];
	        this.gpuMode = source["gpuMode"];
	        this.sortOrder = source["sortOrder"];
	        this.tags = source["tags"];
	        this.lastLaunched = source["lastLaunched"];
	        this.launchCount = source["launchCount"];
	        this.notes = source["notes"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.twoFa = source["twoFa"];
	        this.group = source["group"];
	        this.lockHash = source["lockHash"];
	        this.lockSalt = source["lockSalt"];
	        this.hidden = source["hidden"];
	    }
	}
	export class Proxy {
	    id: string;
	    name: string;
	    url: string;
	    type: string;
	    note: string;
	    lastTested: number;
	    lastOk: boolean;
	    lastIp: string;
	    lastGeo: string;
	    lastMs: number;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new Proxy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.url = source["url"];
	        this.type = source["type"];
	        this.note = source["note"];
	        this.lastTested = source["lastTested"];
	        this.lastOk = source["lastOk"];
	        this.lastIp = source["lastIp"];
	        this.lastGeo = source["lastGeo"];
	        this.lastMs = source["lastMs"];
	        this.lastError = source["lastError"];
	    }
	}

}

export namespace xray {
	
	export class Fields {
	    protocol: string;
	    name: string;
	    address: string;
	    port: number;
	    id: string;
	    method: string;
	    flow: string;
	    encryption: string;
	    network: string;
	    host: string;
	    path: string;
	    security: string;
	    sni: string;
	    fingerprint: string;
	    alpn: string;
	    publicKey: string;
	    shortId: string;
	    spiderX: string;
	    mldsa65Verify: string;
	    extra: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Fields(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.protocol = source["protocol"];
	        this.name = source["name"];
	        this.address = source["address"];
	        this.port = source["port"];
	        this.id = source["id"];
	        this.method = source["method"];
	        this.flow = source["flow"];
	        this.encryption = source["encryption"];
	        this.network = source["network"];
	        this.host = source["host"];
	        this.path = source["path"];
	        this.security = source["security"];
	        this.sni = source["sni"];
	        this.fingerprint = source["fingerprint"];
	        this.alpn = source["alpn"];
	        this.publicKey = source["publicKey"];
	        this.shortId = source["shortId"];
	        this.spiderX = source["spiderX"];
	        this.mldsa65Verify = source["mldsa65Verify"];
	        this.extra = source["extra"];
	    }
	}

}

