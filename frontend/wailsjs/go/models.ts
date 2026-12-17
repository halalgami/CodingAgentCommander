export namespace bedrock {
	
	export class Model {
	    id: string;
	    label: string;
	    upstream: string;
	    region: string;
	    anthropic: boolean;
	    agentCapable: boolean;
	    maxInputTokens: number;
	    maxOutputTokens: number;
	    vision: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Model(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.upstream = source["upstream"];
	        this.region = source["region"];
	        this.anthropic = source["anthropic"];
	        this.agentCapable = source["agentCapable"];
	        this.maxInputTokens = source["maxInputTokens"];
	        this.maxOutputTokens = source["maxOutputTokens"];
	        this.vision = source["vision"];
	    }
	}

}

export namespace city {
	
	export class Block {
	    week: string;
	    hours: number;
	    sessions: number;
	
	    static createFrom(source: any = {}) {
	        return new Block(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.week = source["week"];
	        this.hours = source["hours"];
	        this.sessions = source["sessions"];
	    }
	}
	export class Building {
	    sessionID: string;
	    title: string;
	    archetype: string;
	    hours: number;
	    seed: number;
	    startedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Building(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionID = source["sessionID"];
	        this.title = source["title"];
	        this.archetype = source["archetype"];
	        this.hours = source["hours"];
	        this.seed = source["seed"];
	        this.startedAt = source["startedAt"];
	    }
	}
	export class Landmark {
	    kind: string;
	    sessionID: string;
	
	    static createFrom(source: any = {}) {
	        return new Landmark(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.sessionID = source["sessionID"];
	    }
	}
	export class Plaque {
	    id: string;
	    name: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new Plaque(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.at = source["at"];
	    }
	}
	export class District {
	    key: string;
	    label: string;
	    rank: string;
	    hours: number;
	    plot: number;
	    land: number;
	    roads: number;
	    parks: number;
	    cracks: number;
	    oldTown: boolean;
	    ruins: boolean;
	    plaques: Plaque[];
	    buildings: Building[];
	    blocks: Block[];
	    oldTownCount: number;
	    landmarks: Landmark[];
	
	    static createFrom(source: any = {}) {
	        return new District(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.rank = source["rank"];
	        this.hours = source["hours"];
	        this.plot = source["plot"];
	        this.land = source["land"];
	        this.roads = source["roads"];
	        this.parks = source["parks"];
	        this.cracks = source["cracks"];
	        this.oldTown = source["oldTown"];
	        this.ruins = source["ruins"];
	        this.plaques = this.convertValues(source["plaques"], Plaque);
	        this.buildings = this.convertValues(source["buildings"], Building);
	        this.blocks = this.convertValues(source["blocks"], Block);
	        this.oldTownCount = source["oldTownCount"];
	        this.landmarks = this.convertValues(source["landmarks"], Landmark);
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
	export class CityView {
	    districts: District[];
	    locked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CityView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.districts = this.convertValues(source["districts"], District);
	        this.locked = source["locked"];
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

export namespace codecity {
	
	export class Slab {
	    folder: string;
	    files: number;
	    code: number;
	
	    static createFrom(source: any = {}) {
	        return new Slab(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.files = source["files"];
	        this.code = source["code"];
	    }
	}
	export class Touch {
	    reads: number;
	    edits: number;
	    writes: number;
	    lastAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Touch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reads = source["reads"];
	        this.edits = source["edits"];
	        this.writes = source["writes"];
	        this.lastAt = source["lastAt"];
	    }
	}
	export class File {
	    path: string;
	    folder: string;
	    lang: string;
	    code: number;
	    complexity: number;
	    todos: number;
	    hotspot: number;
	    flagged: boolean;
	    test: boolean;
	    ghost: boolean;
	    new: boolean;
	    touch: Touch;
	
	    static createFrom(source: any = {}) {
	        return new File(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.folder = source["folder"];
	        this.lang = source["lang"];
	        this.code = source["code"];
	        this.complexity = source["complexity"];
	        this.todos = source["todos"];
	        this.hotspot = source["hotspot"];
	        this.flagged = source["flagged"];
	        this.test = source["test"];
	        this.ghost = source["ghost"];
	        this.new = source["new"];
	        this.touch = this.convertValues(source["touch"], Touch);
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
	export class Folder {
	    path: string;
	    code: number;
	
	    static createFrom(source: any = {}) {
	        return new Folder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.code = source["code"];
	    }
	}
	export class CodeView {
	    key: string;
	    label: string;
	    locked: boolean;
	    noMetrics: boolean;
	    missing: boolean;
	    scannedAt: number;
	    folders: Folder[];
	    files: File[];
	    slabs: Slab[];
	
	    static createFrom(source: any = {}) {
	        return new CodeView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.locked = source["locked"];
	        this.noMetrics = source["noMetrics"];
	        this.missing = source["missing"];
	        this.scannedAt = source["scannedAt"];
	        this.folders = this.convertValues(source["folders"], Folder);
	        this.files = this.convertValues(source["files"], File);
	        this.slabs = this.convertValues(source["slabs"], Slab);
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

export namespace config {
	
	export class Helper {
	    provider: string;
	    model: string;
	
	    static createFrom(source: any = {}) {
	        return new Helper(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = source["model"];
	    }
	}
	export class Override {
	    model: string;
	    imageText?: string;
	    imageHelper?: Helper;
	    helperOnlyLowText?: boolean;
	    pdf?: string;
	    search?: string;
	    reasoning?: string;
	
	    static createFrom(source: any = {}) {
	        return new Override(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.imageText = source["imageText"];
	        this.imageHelper = this.convertValues(source["imageHelper"], Helper);
	        this.helperOnlyLowText = source["helperOnlyLowText"];
	        this.pdf = source["pdf"];
	        this.search = source["search"];
	        this.reasoning = source["reasoning"];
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
	export class Profile {
	    id: string;
	    name: string;
	    imageText: string;
	    imageHelper: Helper;
	    helperOnlyLowText: boolean;
	    pdf: string;
	    search: string;
	    reasoning: string;
	    awsGuard: boolean;
	    overrides: Override[];
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.imageText = source["imageText"];
	        this.imageHelper = this.convertValues(source["imageHelper"], Helper);
	        this.helperOnlyLowText = source["helperOnlyLowText"];
	        this.pdf = source["pdf"];
	        this.search = source["search"];
	        this.reasoning = source["reasoning"];
	        this.awsGuard = source["awsGuard"];
	        this.overrides = this.convertValues(source["overrides"], Override);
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

export namespace deps {
	
	export class Tool {
	    name: string;
	    label: string;
	    found: boolean;
	    path: string;
	    version: string;
	    managed: boolean;
	    canInstall: boolean;
	    required: boolean;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new Tool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.label = source["label"];
	        this.found = source["found"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.managed = source["managed"];
	        this.canInstall = source["canInstall"];
	        this.required = source["required"];
	        this.hint = source["hint"];
	    }
	}

}

export namespace dochelper {
	
	export class Record {
	    action: string;
	    modelId: string;
	    modelLabel: string;
	    docHash: string;
	    question?: string;
	    created: number;
	    result: number[];
	
	    static createFrom(source: any = {}) {
	        return new Record(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.modelId = source["modelId"];
	        this.modelLabel = source["modelLabel"];
	        this.docHash = source["docHash"];
	        this.question = source["question"];
	        this.created = source["created"];
	        this.result = source["result"];
	    }
	}

}

export namespace ingest {
	
	export class Progress {
	    files: number;
	    total: number;
	    bytes: number;
	    done: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Progress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.total = source["total"];
	        this.bytes = source["bytes"];
	        this.done = source["done"];
	    }
	}

}

export namespace live {
	
	export class Agent {
	    id: string;
	    type: string;
	    description: string;
	    model: string;
	    background: boolean;
	    depth: number;
	    state: string;
	    tool: string;
	    target: string;
	    targetRel: string;
	    startedMs: number;
	    endedMs: number;
	    tools: number;
	
	    static createFrom(source: any = {}) {
	        return new Agent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.description = source["description"];
	        this.model = source["model"];
	        this.background = source["background"];
	        this.depth = source["depth"];
	        this.state = source["state"];
	        this.tool = source["tool"];
	        this.target = source["target"];
	        this.targetRel = source["targetRel"];
	        this.startedMs = source["startedMs"];
	        this.endedMs = source["endedMs"];
	        this.tools = source["tools"];
	    }
	}
	export class Session {
	    id: string;
	    cwd: string;
	    branch: string;
	    title: string;
	    summary: string;
	    state: string;
	    tool: string;
	    target: string;
	    targetRel: string;
	    compactedMs: number;
	    sinceMs: number;
	    turnOpen: boolean;
	    unread: boolean;
	    external: boolean;
	    contextTokens: number;
	    messages: number;
	    lastEventMs: number;
	    model: string;
	    crew: Agent[];
	    delegating: number;
	    crewOut: number;
	    orphan: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.cwd = source["cwd"];
	        this.branch = source["branch"];
	        this.title = source["title"];
	        this.summary = source["summary"];
	        this.state = source["state"];
	        this.tool = source["tool"];
	        this.target = source["target"];
	        this.targetRel = source["targetRel"];
	        this.compactedMs = source["compactedMs"];
	        this.sinceMs = source["sinceMs"];
	        this.turnOpen = source["turnOpen"];
	        this.unread = source["unread"];
	        this.external = source["external"];
	        this.contextTokens = source["contextTokens"];
	        this.messages = source["messages"];
	        this.lastEventMs = source["lastEventMs"];
	        this.model = source["model"];
	        this.crew = this.convertValues(source["crew"], Agent);
	        this.delegating = source["delegating"];
	        this.crewOut = source["crewOut"];
	        this.orphan = source["orphan"];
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
	export class TimelineEvent {
	    session: string;
	    at: number;
	    kind: string;
	    label: string;
	    agent?: string;
	
	    static createFrom(source: any = {}) {
	        return new TimelineEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.session = source["session"];
	        this.at = source["at"];
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.agent = source["agent"];
	    }
	}

}

export namespace localollama {
	
	export class State {
	    found: boolean;
	    managed: boolean;
	    installed: boolean;
	    canInstall: boolean;
	    updateAvailable: boolean;
	    tooOld: boolean;
	    base: string;
	    version: string;
	    exposed: string[];
	    userInstalled: string;
	    nonLoopbackHost: string;
	    platform: string;
	    minVersion: string;
	    pinVersion: string;
	    pinSize: number;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.found = source["found"];
	        this.managed = source["managed"];
	        this.installed = source["installed"];
	        this.canInstall = source["canInstall"];
	        this.updateAvailable = source["updateAvailable"];
	        this.tooOld = source["tooOld"];
	        this.base = source["base"];
	        this.version = source["version"];
	        this.exposed = source["exposed"];
	        this.userInstalled = source["userInstalled"];
	        this.nonLoopbackHost = source["nonLoopbackHost"];
	        this.platform = source["platform"];
	        this.minVersion = source["minVersion"];
	        this.pinVersion = source["pinVersion"];
	        this.pinSize = source["pinSize"];
	    }
	}

}

export namespace main {
	
	export class AskView {
	    question: string;
	    queries: stats.Query[];
	    results: stats.Result[];
	    answer: string;
	    error?: string;
	    disclosure: string;
	
	    static createFrom(source: any = {}) {
	        return new AskView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.question = source["question"];
	        this.queries = this.convertValues(source["queries"], stats.Query);
	        this.results = this.convertValues(source["results"], stats.Result);
	        this.answer = source["answer"];
	        this.error = source["error"];
	        this.disclosure = source["disclosure"];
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
	export class Rejection {
	    name: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new Rejection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.reason = source["reason"];
	    }
	}
	export class Attachment {
	    id: string;
	    path: string;
	    name: string;
	    kind: string;
	    thumb: string;
	    originalName: string;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.thumb = source["thumb"];
	        this.originalName = source["originalName"];
	    }
	}
	export class AttachResult {
	    inserted: Attachment[];
	    rejected: Rejection[];
	
	    static createFrom(source: any = {}) {
	        return new AttachResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.inserted = this.convertValues(source["inserted"], Attachment);
	        this.rejected = this.convertValues(source["rejected"], Rejection);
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
	
	export class BriefPoint {
	    text: string;
	    chart: string;
	
	    static createFrom(source: any = {}) {
	        return new BriefPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.chart = source["chart"];
	    }
	}
	export class Brief {
	    week: string;
	    headline: string;
	    points: BriefPoint[];
	    model: string;
	    at: string;
	
	    static createFrom(source: any = {}) {
	        return new Brief(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.week = source["week"];
	        this.headline = source["headline"];
	        this.points = this.convertValues(source["points"], BriefPoint);
	        this.model = source["model"];
	        this.at = source["at"];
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
	
	export class BriefingView {
	    locked: boolean;
	    week: string;
	    brief?: Brief;
	    running: boolean;
	    disclosure: string;
	    askDisclosure: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new BriefingView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.locked = source["locked"];
	        this.week = source["week"];
	        this.brief = this.convertValues(source["brief"], Brief);
	        this.running = source["running"];
	        this.disclosure = source["disclosure"];
	        this.askDisclosure = source["askDisclosure"];
	        this.error = source["error"];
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
	export class BuildInfo {
	    version: string;
	    commit: string;
	    buildDate: string;
	
	    static createFrom(source: any = {}) {
	        return new BuildInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.commit = source["commit"];
	        this.buildDate = source["buildDate"];
	    }
	}
	export class CandidateView {
	    token: string;
	    name: string;
	    source: string;
	    size: number;
	    license: string;
	    downloads: number;
	    updated: number;
	    gated: boolean;
	    vision: boolean;
	    split: boolean;
	    installed: boolean;
	    role: string;
	    why: string;
	
	    static createFrom(source: any = {}) {
	        return new CandidateView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.size = source["size"];
	        this.license = source["license"];
	        this.downloads = source["downloads"];
	        this.updated = source["updated"];
	        this.gated = source["gated"];
	        this.vision = source["vision"];
	        this.split = source["split"];
	        this.installed = source["installed"];
	        this.role = source["role"];
	        this.why = source["why"];
	    }
	}
	export class ClipInfo {
	    w: number;
	    h: number;
	    srcFps: number;
	    fps: number;
	    frames: number;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new ClipInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.w = source["w"];
	        this.h = source["h"];
	        this.srcFps = source["srcFps"];
	        this.fps = source["fps"];
	        this.frames = source["frames"];
	        this.seconds = source["seconds"];
	    }
	}
	export class CommanderView {
	    level: number;
	    xp: number;
	    next: number;
	    unlocks: store.Unlock[];
	
	    static createFrom(source: any = {}) {
	        return new CommanderView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.level = source["level"];
	        this.xp = source["xp"];
	        this.next = source["next"];
	        this.unlocks = this.convertValues(source["unlocks"], store.Unlock);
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
	export class CompanionJiggle {
	    hair: number;
	    bust: number;
	    skirt: number;
	
	    static createFrom(source: any = {}) {
	        return new CompanionJiggle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hair = source["hair"];
	        this.bust = source["bust"];
	        this.skirt = source["skirt"];
	    }
	}
	export class CompanionConfig {
	    enabled: boolean;
	    kind: string;
	    size: number;
	    opacity: number;
	    jiggle: CompanionJiggle;
	    modelPath: string;
	    packPath: string;
	
	    static createFrom(source: any = {}) {
	        return new CompanionConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.kind = source["kind"];
	        this.size = source["size"];
	        this.opacity = source["opacity"];
	        this.jiggle = this.convertValues(source["jiggle"], CompanionJiggle);
	        this.modelPath = source["modelPath"];
	        this.packPath = source["packPath"];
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
	
	export class SessionMood {
	    windowID: string;
	    name: string;
	    status: string;
	    statusSinceMs: number;
	    lastFinishMs: number;
	    errorMs: number;
	    ackMs: number;
	
	    static createFrom(source: any = {}) {
	        return new SessionMood(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowID = source["windowID"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.statusSinceMs = source["statusSinceMs"];
	        this.lastFinishMs = source["lastFinishMs"];
	        this.errorMs = source["errorMs"];
	        this.ackMs = source["ackMs"];
	    }
	}
	export class CompanionState {
	    sessions: SessionMood[];
	    selected: string;
	    running: number;
	    finished: number;
	    finishSeq: number;
	    lastFinished: string;
	    freshInstall: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CompanionState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessions = this.convertValues(source["sessions"], SessionMood);
	        this.selected = source["selected"];
	        this.running = source["running"];
	        this.finished = source["finished"];
	        this.finishSeq = source["finishSeq"];
	        this.lastFinished = source["lastFinished"];
	        this.freshInstall = source["freshInstall"];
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
	export class DashSnapshot {
	    sessions: live.Session[];
	    projects: store.ProjectInfo[];
	    timeline: Record<string, Array<live.TimelineEvent>>;
	
	    static createFrom(source: any = {}) {
	        return new DashSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessions = this.convertValues(source["sessions"], live.Session);
	        this.projects = this.convertValues(source["projects"], store.ProjectInfo);
	        this.timeline = this.convertValues(source["timeline"], Array<live.TimelineEvent>, true);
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
	export class DocEntry {
	    rel: string;
	    modTime: number;
	    size: number;
	    sinceStart: boolean;
	    type: string;
	
	    static createFrom(source: any = {}) {
	        return new DocEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rel = source["rel"];
	        this.modTime = source["modTime"];
	        this.size = source["size"];
	        this.sinceStart = source["sinceStart"];
	        this.type = source["type"];
	    }
	}
	export class DocHeading {
	    level: number;
	    text: string;
	    id: string;
	
	    static createFrom(source: any = {}) {
	        return new DocHeading(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.level = source["level"];
	        this.text = source["text"];
	        this.id = source["id"];
	    }
	}
	export class HelperRunning {
	    id: string;
	    action: string;
	    question: string;
	    modelId: string;
	    started: number;
	
	    static createFrom(source: any = {}) {
	        return new HelperRunning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.action = source["action"];
	        this.question = source["question"];
	        this.modelId = source["modelId"];
	        this.started = source["started"];
	    }
	}
	export class DocHelperView {
	    summary?: dochelper.Record;
	    caveats?: dochelper.Record;
	    asks: dochelper.Record[];
	    currentHash: string;
	    running: HelperRunning[];
	    tooLarge: boolean;
	    sizeKB: number;
	    errors: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new DocHelperView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.summary = this.convertValues(source["summary"], dochelper.Record);
	        this.caveats = this.convertValues(source["caveats"], dochelper.Record);
	        this.asks = this.convertValues(source["asks"], dochelper.Record);
	        this.currentHash = source["currentHash"];
	        this.running = this.convertValues(source["running"], HelperRunning);
	        this.tooLarge = source["tooLarge"];
	        this.sizeKB = source["sizeKB"];
	        this.errors = source["errors"];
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
	export class DocLink {
	    text: string;
	    href: string;
	
	    static createFrom(source: any = {}) {
	        return new DocLink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.href = source["href"];
	    }
	}
	export class DocListing {
	    entries: DocEntry[];
	    root: string;
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DocListing(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entries = this.convertValues(source["entries"], DocEntry);
	        this.root = source["root"];
	        this.truncated = source["truncated"];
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
	export class DocRender {
	    html: string;
	    css: string;
	    kind: string;
	    lang: string;
	    links: DocLink[];
	    headings: DocHeading[];
	    contentsHtml: string;
	
	    static createFrom(source: any = {}) {
	        return new DocRender(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.html = source["html"];
	        this.css = source["css"];
	        this.kind = source["kind"];
	        this.lang = source["lang"];
	        this.links = this.convertValues(source["links"], DocLink);
	        this.headings = this.convertValues(source["headings"], DocHeading);
	        this.contentsHtml = source["contentsHtml"];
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
	export class FitView {
	    weights: number;
	    projector: number;
	    kv: number;
	    need: number;
	    budget: number;
	    diskNeed: number;
	    diskFree: number;
	    fits: boolean;
	    diskOk: boolean;
	    known: boolean;
	    platform: string;
	    contexts: localollama.CtxChoice[];
	    token: string;
	    ctx: number;
	    defaultSession: number;
	    defaultHelper: number;
	    size: number;
	    vision: boolean;
	    archError: string;
	
	    static createFrom(source: any = {}) {
	        return new FitView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.weights = source["weights"];
	        this.projector = source["projector"];
	        this.kv = source["kv"];
	        this.need = source["need"];
	        this.budget = source["budget"];
	        this.diskNeed = source["diskNeed"];
	        this.diskFree = source["diskFree"];
	        this.fits = source["fits"];
	        this.diskOk = source["diskOk"];
	        this.known = source["known"];
	        this.platform = source["platform"];
	        this.contexts = this.convertValues(source["contexts"], localollama.CtxChoice);
	        this.token = source["token"];
	        this.ctx = source["ctx"];
	        this.defaultSession = source["defaultSession"];
	        this.defaultHelper = source["defaultHelper"];
	        this.size = source["size"];
	        this.vision = source["vision"];
	        this.archError = source["archError"];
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
	export class FolderSuggestion {
	    path: string;
	    label: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new FolderSuggestion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.label = source["label"];
	        this.source = source["source"];
	    }
	}
	export class GitState {
	    branch: string;
	    sha: string;
	
	    static createFrom(source: any = {}) {
	        return new GitState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.branch = source["branch"];
	        this.sha = source["sha"];
	    }
	}
	
	export class HelperStatusView {
	    name: string;
	    state: string;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new HelperStatusView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.state = source["state"];
	        this.detail = source["detail"];
	    }
	}
	export class KeyInfo {
	    env: string;
	    set: boolean;
	    optional: boolean;
	
	    static createFrom(source: any = {}) {
	        return new KeyInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.env = source["env"];
	        this.set = source["set"];
	        this.optional = source["optional"];
	    }
	}
	export class LedgerStatus {
	    enabled: boolean;
	    storeTitles: boolean;
	    readOnly: boolean;
	    excluded: string[];
	    progress: ingest.Progress;
	    lastError: string;
	    dir: string;
	    hasData: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LedgerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.storeTitles = source["storeTitles"];
	        this.readOnly = source["readOnly"];
	        this.excluded = source["excluded"];
	        this.progress = this.convertValues(source["progress"], ingest.Progress);
	        this.lastError = source["lastError"];
	        this.dir = source["dir"];
	        this.hasData = source["hasData"];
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
	export class LocalResultView {
	    kind: string;
	    model: string;
	    ok: boolean;
	    message: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new LocalResultView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.model = source["model"];
	        this.ok = source["ok"];
	        this.message = source["message"];
	        this.at = source["at"];
	    }
	}
	export class LocalSettingsView {
	    startWithoutAsking: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LocalSettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.startWithoutAsking = source["startWithoutAsking"];
	    }
	}
	export class SeamScore {
	    global: number;
	    block: number;
	    motion: number;
	
	    static createFrom(source: any = {}) {
	        return new SeamScore(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.global = source["global"];
	        this.block = source["block"];
	        this.motion = source["motion"];
	    }
	}
	export class LoopCandidate {
	    in: number;
	    out: number;
	    inS: number;
	    outS: number;
	    score: SeamScore;
	    rating: string;
	
	    static createFrom(source: any = {}) {
	        return new LoopCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.in = source["in"];
	        this.out = source["out"];
	        this.inS = source["inS"];
	        this.outS = source["outS"];
	        this.score = this.convertValues(source["score"], SeamScore);
	        this.rating = source["rating"];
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
	export class LoopSettings {
	    in: number;
	    out: number;
	    crossfade: number;
	    pingPong: boolean;
	    zoom: number;
	    posX: number;
	    posY: number;
	    speed: number;
	
	    static createFrom(source: any = {}) {
	        return new LoopSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.in = source["in"];
	        this.out = source["out"];
	        this.crossfade = source["crossfade"];
	        this.pingPong = source["pingPong"];
	        this.zoom = source["zoom"];
	        this.posX = source["posX"];
	        this.posY = source["posY"];
	        this.speed = source["speed"];
	    }
	}
	export class LoopClip {
	    info: ClipInfo;
	    candidates: LoopCandidate[];
	    filmstrip: string[];
	    settings: LoopSettings;
	    slot: string;
	
	    static createFrom(source: any = {}) {
	        return new LoopClip(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.info = this.convertValues(source["info"], ClipInfo);
	        this.candidates = this.convertValues(source["candidates"], LoopCandidate);
	        this.filmstrip = source["filmstrip"];
	        this.settings = this.convertValues(source["settings"], LoopSettings);
	        this.slot = source["slot"];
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
	export class LoopPreview {
	    id: string;
	    bytes: number;
	    frames: number;
	    w: number;
	    h: number;
	    fps: number;
	    seconds: number;
	    overBudget: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LoopPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.bytes = source["bytes"];
	        this.frames = source["frames"];
	        this.w = source["w"];
	        this.h = source["h"];
	        this.fps = source["fps"];
	        this.seconds = source["seconds"];
	        this.overBudget = source["overBudget"];
	    }
	}
	
	export class LoopToolsInfo {
	    ok: boolean;
	    missing: string[];
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new LoopToolsInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.missing = source["missing"];
	        this.hint = source["hint"];
	    }
	}
	export class ModelDetail {
	    id: string;
	    label: string;
	    provider: string;
	    routed: boolean;
	    upstream: string;
	    apiBase: string;
	    keyEnv: string;
	    region: string;
	    contextWindow: number;
	    maxOutputTokens: number;
	    autoContinue: boolean;
	    autoContinueSet: boolean;
	    autoContinueReady: boolean;
	    retired: boolean;
	    capabilities: string[];
	    localRoles: string[];
	    localChecked: boolean;
	    localFail: string;
	    numCtx: number;
	    localSize: number;
	    localSource: string;
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.provider = source["provider"];
	        this.routed = source["routed"];
	        this.upstream = source["upstream"];
	        this.apiBase = source["apiBase"];
	        this.keyEnv = source["keyEnv"];
	        this.region = source["region"];
	        this.contextWindow = source["contextWindow"];
	        this.maxOutputTokens = source["maxOutputTokens"];
	        this.autoContinue = source["autoContinue"];
	        this.autoContinueSet = source["autoContinueSet"];
	        this.autoContinueReady = source["autoContinueReady"];
	        this.retired = source["retired"];
	        this.capabilities = source["capabilities"];
	        this.localRoles = source["localRoles"];
	        this.localChecked = source["localChecked"];
	        this.localFail = source["localFail"];
	        this.numCtx = source["numCtx"];
	        this.localSize = source["localSize"];
	        this.localSource = source["localSource"];
	        this.missing = source["missing"];
	    }
	}
	export class ModelInfo {
	    id: string;
	    label: string;
	    routed: boolean;
	    ready: boolean;
	    default: boolean;
	    provider: string;
	    launchable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.routed = source["routed"];
	        this.ready = source["ready"];
	        this.default = source["default"];
	        this.provider = source["provider"];
	        this.launchable = source["launchable"];
	    }
	}
	export class ModelInput {
	    id: string;
	    label: string;
	    provider: string;
	    upstream: string;
	    apiBase: string;
	    keyEnv: string;
	    region: string;
	    maxInputTokens: number;
	    maxOutputTokens: number;
	    capabilities: string[];
	    thinkingLevels: string[];
	    thinkingDefault: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.provider = source["provider"];
	        this.upstream = source["upstream"];
	        this.apiBase = source["apiBase"];
	        this.keyEnv = source["keyEnv"];
	        this.region = source["region"];
	        this.maxInputTokens = source["maxInputTokens"];
	        this.maxOutputTokens = source["maxOutputTokens"];
	        this.capabilities = source["capabilities"];
	        this.thinkingLevels = source["thinkingLevels"];
	        this.thinkingDefault = source["thinkingDefault"];
	    }
	}
	export class OllamaModel {
	    id: string;
	    label: string;
	    upstream: string;
	    capabilities: string[];
	    contextLength: number;
	    thinkingLevels: string[];
	    thinkingDefault: string;
	
	    static createFrom(source: any = {}) {
	        return new OllamaModel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.upstream = source["upstream"];
	        this.capabilities = source["capabilities"];
	        this.contextLength = source["contextLength"];
	        this.thinkingLevels = source["thinkingLevels"];
	        this.thinkingDefault = source["thinkingDefault"];
	    }
	}
	export class PackLoop {
	    motion: string;
	    poster: string;
	    motionId: string;
	    posterId: string;
	    seconds: number;
	    seam: string;
	    hasSource: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackLoop(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.motion = source["motion"];
	        this.poster = source["poster"];
	        this.motionId = source["motionId"];
	        this.posterId = source["posterId"];
	        this.seconds = source["seconds"];
	        this.seam = source["seam"];
	        this.hasSource = source["hasSource"];
	    }
	}
	export class PackLoops {
	    blend: string;
	    slots: Record<string, PackLoop>;
	
	    static createFrom(source: any = {}) {
	        return new PackLoops(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.blend = source["blend"];
	        this.slots = this.convertValues(source["slots"], PackLoop, true);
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
	export class PackCanvas {
	    w: number;
	    h: number;
	    scale: number;
	    anchor: string;
	
	    static createFrom(source: any = {}) {
	        return new PackCanvas(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.w = source["w"];
	        this.h = source["h"];
	        this.scale = source["scale"];
	        this.anchor = source["anchor"];
	    }
	}
	export class Pack {
	    schema: number;
	    name: string;
	    author: string;
	    license: string;
	    canvas: PackCanvas;
	    alpha: boolean;
	    slots: Record<string, Array<PackVariant>>;
	    loops?: PackLoops;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new Pack(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schema = source["schema"];
	        this.name = source["name"];
	        this.author = source["author"];
	        this.license = source["license"];
	        this.canvas = this.convertValues(source["canvas"], PackCanvas);
	        this.alpha = source["alpha"];
	        this.slots = this.convertValues(source["slots"], Array<PackVariant>, true);
	        this.loops = this.convertValues(source["loops"], PackLoops);
	        this.warnings = source["warnings"];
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
	export class PackAnim {
	    strip: string;
	    frames: number;
	    fps: number;
	
	    static createFrom(source: any = {}) {
	        return new PackAnim(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.strip = source["strip"];
	        this.frames = source["frames"];
	        this.fps = source["fps"];
	    }
	}
	export class PackVariantInfo {
	    slot: string;
	    when: string;
	    mood?: string;
	    file: string;
	    preview: string;
	    focusX: number;
	    focusY: number;
	    prompt?: string;
	    model?: string;
	    seed?: string;
	    generatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new PackVariantInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slot = source["slot"];
	        this.when = source["when"];
	        this.mood = source["mood"];
	        this.file = source["file"];
	        this.preview = source["preview"];
	        this.focusX = source["focusX"];
	        this.focusY = source["focusY"];
	        this.prompt = source["prompt"];
	        this.model = source["model"];
	        this.seed = source["seed"];
	        this.generatedAt = source["generatedAt"];
	    }
	}
	export class PackBrowse {
	    name: string;
	    path: string;
	    hasBase: boolean;
	    variants: PackVariantInfo[];
	    warnings: string[];
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackBrowse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.hasBase = source["hasBase"];
	        this.variants = this.convertValues(source["variants"], PackVariantInfo);
	        this.warnings = source["warnings"];
	        this.missing = source["missing"];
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
	
	export class PackGenBase {
	    path: string;
	    w: number;
	    h: number;
	    warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenBase(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.w = source["w"];
	        this.h = source["h"];
	        this.warning = source["warning"];
	    }
	}
	export class PackGenCondition {
	    name: string;
	    class: string;
	    slots: string[];
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenCondition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.class = source["class"];
	        this.slots = source["slots"];
	        this.label = source["label"];
	    }
	}
	export class PackGenCost {
	    usd: number;
	    known: boolean;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenCost(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.usd = source["usd"];
	        this.known = source["known"];
	        this.note = source["note"];
	    }
	}
	export class PackGenItem {
	    slot: string;
	    when: string;
	    status: string;
	    error?: string;
	    preview?: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slot = source["slot"];
	        this.when = source["when"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.preview = source["preview"];
	    }
	}
	export class PackGenModel {
	    id: string;
	    label: string;
	    mode: string;
	    usd: number;
	    known: boolean;
	    refusal?: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenModel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.mode = source["mode"];
	        this.usd = source["usd"];
	        this.known = source["known"];
	        this.refusal = source["refusal"];
	        this.note = source["note"];
	    }
	}
	export class PackGenProvider {
	    id: string;
	    models: PackGenModel[];
	    hasKey: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackGenProvider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.models = this.convertValues(source["models"], PackGenModel);
	        this.hasKey = source["hasKey"];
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
	export class PackGenSlot {
	    slot: string;
	    when: string;
	    staging: string;
	    prompt: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenSlot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slot = source["slot"];
	        this.when = source["when"];
	        this.staging = source["staging"];
	        this.prompt = source["prompt"];
	    }
	}
	export class PackGenRequest {
	    name: string;
	    providerId: string;
	    model: string;
	    styleId: string;
	    basePath: string;
	    slots: PackGenSlot[];
	    regenerate: boolean;
	    packPath: string;
	    overwrite: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackGenRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.providerId = source["providerId"];
	        this.model = source["model"];
	        this.styleId = source["styleId"];
	        this.basePath = source["basePath"];
	        this.slots = this.convertValues(source["slots"], PackGenSlot);
	        this.regenerate = source["regenerate"];
	        this.packPath = source["packPath"];
	        this.overwrite = source["overwrite"];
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
	
	export class PackGenState {
	    id: string;
	    name: string;
	    status: string;
	    total: number;
	    done: number;
	    billed: number;
	    items: PackGenItem[];
	    error?: string;
	    saved: boolean;
	    hasArt: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackGenState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.total = source["total"];
	        this.done = source["done"];
	        this.billed = source["billed"];
	        this.items = this.convertValues(source["items"], PackGenItem);
	        this.error = source["error"];
	        this.saved = source["saved"];
	        this.hasArt = source["hasArt"];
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
	export class PackGenStyle {
	    id: string;
	    label: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new PackGenStyle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.text = source["text"];
	    }
	}
	
	
	export class PackSummary {
	    name: string;
	    path: string;
	    folder: string;
	    scenes: number;
	    thumb: string;
	    hasBase: boolean;
	    active: boolean;
	    warnings: number;
	    loops: number;
	    motion: string;
	
	    static createFrom(source: any = {}) {
	        return new PackSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.folder = source["folder"];
	        this.scenes = source["scenes"];
	        this.thumb = source["thumb"];
	        this.hasBase = source["hasBase"];
	        this.active = source["active"];
	        this.warnings = source["warnings"];
	        this.loops = source["loops"];
	        this.motion = source["motion"];
	    }
	}
	export class PackVariant {
	    id: string;
	    file: string;
	    mood: string;
	    rarity: number;
	    when: string;
	    weight: number;
	    focusX: number;
	    focusY: number;
	    headScale: number;
	    anim?: PackAnim;
	    meta: Record<string, string>;
	    motion: string;
	    motionId: string;
	    standIn?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PackVariant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.file = source["file"];
	        this.mood = source["mood"];
	        this.rarity = source["rarity"];
	        this.when = source["when"];
	        this.weight = source["weight"];
	        this.focusX = source["focusX"];
	        this.focusY = source["focusY"];
	        this.headScale = source["headScale"];
	        this.anim = this.convertValues(source["anim"], PackAnim);
	        this.meta = source["meta"];
	        this.motion = source["motion"];
	        this.motionId = source["motionId"];
	        this.standIn = source["standIn"];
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
	
	export class UsageWindow {
	    key: string;
	    label: string;
	    weekly: boolean;
	    utilization: number;
	    resetsAt: string;
	
	    static createFrom(source: any = {}) {
	        return new UsageWindow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.weekly = source["weekly"];
	        this.utilization = source["utilization"];
	        this.resetsAt = source["resetsAt"];
	    }
	}
	export class PlanUsage {
	    windows: UsageWindow[];
	    fetchedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new PlanUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windows = this.convertValues(source["windows"], UsageWindow);
	        this.fetchedAt = source["fetchedAt"];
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
	export class PowerInfo {
	    lowPower: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PowerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lowPower = source["lowPower"];
	    }
	}
	export class ProfileSummaryView {
	    lines: string[];
	    mismatch: string;
	    native: boolean;
	    memoryWarning: string;
	    localQueueNote: string;
	
	    static createFrom(source: any = {}) {
	        return new ProfileSummaryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lines = source["lines"];
	        this.mismatch = source["mismatch"];
	        this.native = source["native"];
	        this.memoryWarning = source["memoryWarning"];
	        this.localQueueNote = source["localQueueNote"];
	    }
	}
	export class ProfileView {
	    profile: config.Profile;
	    builtIn: boolean;
	    default: boolean;
	    folders: string[];
	
	    static createFrom(source: any = {}) {
	        return new ProfileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profile = this.convertValues(source["profile"], config.Profile);
	        this.builtIn = source["builtIn"];
	        this.default = source["default"];
	        this.folders = source["folders"];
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
	export class ProjectProgress {
	    key: string;
	    label: string;
	    rank: string;
	    hours: number;
	    difficulty: number;
	    heroes: progress.Hero[];
	    unlocks: store.Unlock[];
	
	    static createFrom(source: any = {}) {
	        return new ProjectProgress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.rank = source["rank"];
	        this.hours = source["hours"];
	        this.difficulty = source["difficulty"];
	        this.heroes = this.convertValues(source["heroes"], progress.Hero);
	        this.unlocks = this.convertValues(source["unlocks"], store.Unlock);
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
	export class ProgressView {
	    commander: CommanderView;
	    projects: ProjectProgress[];
	    live: progress.Hero[];
	    locked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProgressView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.commander = this.convertValues(source["commander"], CommanderView);
	        this.projects = this.convertValues(source["projects"], ProjectProgress);
	        this.live = this.convertValues(source["live"], progress.Hero);
	        this.locked = source["locked"];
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
	export class ProjectEntry {
	    folder: string;
	    label?: string;
	    lastModelID: string;
	    lastOpened: number;
	    openCount: number;
	    pinned: boolean;
	    profile?: string;
	    lastProfile?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.label = source["label"];
	        this.lastModelID = source["lastModelID"];
	        this.lastOpened = source["lastOpened"];
	        this.openCount = source["openCount"];
	        this.pinned = source["pinned"];
	        this.profile = source["profile"];
	        this.lastProfile = source["lastProfile"];
	    }
	}
	export class ProjectMetricsView {
	    files: Record<string, scan.FileMetrics>;
	    snapshots: scan.Snapshot[];
	
	    static createFrom(source: any = {}) {
	        return new ProjectMetricsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], scan.FileMetrics, true);
	        this.snapshots = this.convertValues(source["snapshots"], scan.Snapshot);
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
	
	export class ProjectRoom {
	    identity: string;
	    root: string;
	    label: string;
	    roomId: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectRoom(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.identity = source["identity"];
	        this.root = source["root"];
	        this.label = source["label"];
	        this.roomId = source["roomId"];
	    }
	}
	export class ProjectView {
	    folder: string;
	    label: string;
	    lastModelID: string;
	    lastOpened: number;
	    openCount: number;
	    pinned: boolean;
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProjectView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.label = source["label"];
	        this.lastModelID = source["lastModelID"];
	        this.lastOpened = source["lastOpened"];
	        this.openCount = source["openCount"];
	        this.pinned = source["pinned"];
	        this.missing = source["missing"];
	    }
	}
	export class ProviderInfo {
	    type: string;
	    defined: boolean;
	    active: boolean;
	    apiBase: string;
	    region: string;
	    modelCnt: number;
	
	    static createFrom(source: any = {}) {
	        return new ProviderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.defined = source["defined"];
	        this.active = source["active"];
	        this.apiBase = source["apiBase"];
	        this.region = source["region"];
	        this.modelCnt = source["modelCnt"];
	    }
	}
	export class ProviderQuota {
	    provider: string;
	    label: string;
	    supported: boolean;
	    windows: quota.Window[];
	    at: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderQuota(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.label = source["label"];
	        this.supported = source["supported"];
	        this.windows = this.convertValues(source["windows"], quota.Window);
	        this.at = source["at"];
	        this.error = source["error"];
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
	export class QualifyView {
	    roles: string[];
	    fail: string;
	    offerRemove: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QualifyView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roles = source["roles"];
	        this.fail = source["fail"];
	        this.offerRemove = source["offerRemove"];
	    }
	}
	export class QuotaPoint {
	    t: string;
	    u: number;
	
	    static createFrom(source: any = {}) {
	        return new QuotaPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.t = source["t"];
	        this.u = source["u"];
	    }
	}
	export class WindowSeries {
	    key: string;
	    label: string;
	    weekly: boolean;
	    resetsAt: string;
	    points: QuotaPoint[];
	    forecast: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new WindowSeries(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.weekly = source["weekly"];
	        this.resetsAt = source["resetsAt"];
	        this.points = this.convertValues(source["points"], QuotaPoint);
	        this.forecast = source["forecast"];
	        this.note = source["note"];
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
	export class QuotaHistoryView {
	    windows: WindowSeries[];
	    locked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QuotaHistoryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windows = this.convertValues(source["windows"], WindowSeries);
	        this.locked = source["locked"];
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
	export class QuotaNowView {
	    providers: ProviderQuota[];
	
	    static createFrom(source: any = {}) {
	        return new QuotaNowView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = this.convertValues(source["providers"], ProviderQuota);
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
	
	export class RaidPackSummary {
	    dir: string;
	    name: string;
	    count: number;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RaidPackSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.name = source["name"];
	        this.count = source["count"];
	        this.active = source["active"];
	    }
	}
	export class RaidPackView {
	    dir: string;
	    name: string;
	    files: Record<string, string>;
	    heroines: Record<string, raidpack.Heroine>;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new RaidPackView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.name = source["name"];
	        this.files = source["files"];
	        this.heroines = this.convertValues(source["heroines"], raidpack.Heroine, true);
	        this.warnings = source["warnings"];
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
	
	export class RemoveView {
	    removed: boolean;
	    needsConfirm: boolean;
	    profiles: string[];
	    inUse: number;
	    freed: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new RemoveView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.removed = source["removed"];
	        this.needsConfirm = source["needsConfirm"];
	        this.profiles = source["profiles"];
	        this.inUse = source["inUse"];
	        this.freed = source["freed"];
	        this.error = source["error"];
	    }
	}
	export class RoomPost {
	    kind: string;
	    text: string;
	    parent: string;
	    fields: Record<string, string>;
	    files: string[];
	    mentions: string[];
	
	    static createFrom(source: any = {}) {
	        return new RoomPost(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.parent = source["parent"];
	        this.fields = source["fields"];
	        this.files = source["files"];
	        this.mentions = source["mentions"];
	    }
	}
	
	export class SessionInfo {
	    windowID: string;
	    name: string;
	    model: string;
	    warning?: string;
	    profile: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowID = source["windowID"];
	        this.name = source["name"];
	        this.model = source["model"];
	        this.warning = source["warning"];
	        this.profile = source["profile"];
	    }
	}
	
	export class SessionRow {
	    id: string;
	    title: string;
	    startedAt: number;
	    endedAt: number;
	    tokens: number;
	    activeMs: number;
	    commits: number;
	    models: string[];
	
	    static createFrom(source: any = {}) {
	        return new SessionRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.startedAt = source["startedAt"];
	        this.endedAt = source["endedAt"];
	        this.tokens = source["tokens"];
	        this.activeMs = source["activeMs"];
	        this.commits = source["commits"];
	        this.models = source["models"];
	    }
	}
	export class SessionStats {
	    contextTokens: number;
	    contextWindow: number;
	    band: string;
	    turns: number;
	    model: string;
	    provider: string;
	    uptimeSeconds: number;
	    status: string;
	    remoteControl: boolean;
	    cwd: string;
	    sessionID: string;
	    title: string;
	    activity: string;
	    tool: string;
	    target: string;
	    summary: string;
	    activitySince: number;
	    unread: boolean;
	    hotspot: boolean;
	    autoContinues: number;
	    listening?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.contextTokens = source["contextTokens"];
	        this.contextWindow = source["contextWindow"];
	        this.band = source["band"];
	        this.turns = source["turns"];
	        this.model = source["model"];
	        this.provider = source["provider"];
	        this.uptimeSeconds = source["uptimeSeconds"];
	        this.status = source["status"];
	        this.remoteControl = source["remoteControl"];
	        this.cwd = source["cwd"];
	        this.sessionID = source["sessionID"];
	        this.title = source["title"];
	        this.activity = source["activity"];
	        this.tool = source["tool"];
	        this.target = source["target"];
	        this.summary = source["summary"];
	        this.activitySince = source["activitySince"];
	        this.unread = source["unread"];
	        this.hotspot = source["hotspot"];
	        this.autoContinues = source["autoContinues"];
	        this.listening = source["listening"];
	    }
	}
	export class StatsOverviewView {
	    locked: boolean;
	    overview: stats.Overview;
	
	    static createFrom(source: any = {}) {
	        return new StatsOverviewView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.locked = source["locked"];
	        this.overview = this.convertValues(source["overview"], stats.Overview);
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
	export class UpdateView {
	    available: boolean;
	    size: number;
	    token: string;
	    unknown: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.size = source["size"];
	        this.token = source["token"];
	        this.unknown = source["unknown"];
	    }
	}
	
	
	export class WrappedView {
	    year: number;
	    locked: boolean;
	    empty: boolean;
	    tokens: number;
	    activeMs: number;
	    commits: number;
	    costUSD: number;
	    pricedAt: string;
	    topProjects: stats.Row[];
	    biggestDay: stats.Row;
	    models: stats.Row[];
	    level: number;
	    achievements: number;
	    topShare: number;
	    nightShare: number;
	    title: string;
	    years: number[];
	
	    static createFrom(source: any = {}) {
	        return new WrappedView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.year = source["year"];
	        this.locked = source["locked"];
	        this.empty = source["empty"];
	        this.tokens = source["tokens"];
	        this.activeMs = source["activeMs"];
	        this.commits = source["commits"];
	        this.costUSD = source["costUSD"];
	        this.pricedAt = source["pricedAt"];
	        this.topProjects = this.convertValues(source["topProjects"], stats.Row);
	        this.biggestDay = this.convertValues(source["biggestDay"], stats.Row);
	        this.models = this.convertValues(source["models"], stats.Row);
	        this.level = source["level"];
	        this.achievements = source["achievements"];
	        this.topShare = source["topShare"];
	        this.nightShare = source["nightShare"];
	        this.title = source["title"];
	        this.years = source["years"];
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

export namespace progress {
	
	export class Loot {
	    commits: number;
	    lines: number;
	    tests: number;
	
	    static createFrom(source: any = {}) {
	        return new Loot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.commits = source["commits"];
	        this.lines = source["lines"];
	        this.tests = source["tests"];
	    }
	}
	export class Hero {
	    sessionID: string;
	    xp: number;
	    level: number;
	    title: string;
	    tier: number;
	    build: string;
	    mix: Record<string, number>;
	    loot: Loot;
	
	    static createFrom(source: any = {}) {
	        return new Hero(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionID = source["sessionID"];
	        this.xp = source["xp"];
	        this.level = source["level"];
	        this.title = source["title"];
	        this.tier = source["tier"];
	        this.build = source["build"];
	        this.mix = source["mix"];
	        this.loot = this.convertValues(source["loot"], Loot);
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

export namespace quota {
	
	export class Window {
	    key: string;
	    label: string;
	    weekly: boolean;
	    util: number;
	    resetsAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Window(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.weekly = source["weekly"];
	        this.util = source["util"];
	        this.resetsAt = source["resetsAt"];
	    }
	}

}

export namespace raidpack {
	
	export class Heroine {
	    name?: string;
	    tint?: string;
	
	    static createFrom(source: any = {}) {
	        return new Heroine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.tint = source["tint"];
	    }
	}

}

export namespace rates {
	
	export class Plan {
	    name: string;
	    monthlyUSD: number;
	
	    static createFrom(source: any = {}) {
	        return new Plan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.monthlyUSD = source["monthlyUSD"];
	    }
	}
	export class Rate {
	    in: number;
	    out: number;
	    cacheRead: number;
	    cacheWrite: number;
	
	    static createFrom(source: any = {}) {
	        return new Rate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.in = source["in"];
	        this.out = source["out"];
	        this.cacheRead = source["cacheRead"];
	        this.cacheWrite = source["cacheWrite"];
	    }
	}
	export class Settings {
	    overrides?: Record<string, Rate>;
	    plans?: Record<string, Plan>;
	    aiModel?: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.overrides = this.convertValues(source["overrides"], Rate, true);
	        this.plans = this.convertValues(source["plans"], Plan, true);
	        this.aiModel = source["aiModel"];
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

export namespace roomlog {
	
	export class Attachment {
	    name: string;
	    size: number;
	    sha256: string;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	    }
	}

}

export namespace rooms {
	
	export class AttachView {
	    name: string;
	    size: number;
	    sha256: string;
	    have: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AttachView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	        this.have = source["have"];
	    }
	}
	export class CodeView {
	    code: string;
	    net: string;
	    expires: number;
	    words?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CodeView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.net = source["net"];
	        this.expires = source["expires"];
	        this.words = source["words"];
	    }
	}
	export class Draft {
	    id: string;
	    kind: string;
	    text: string;
	    parent?: string;
	    fields?: Record<string, string>;
	    session?: string;
	    at: number;
	    attach?: roomlog.Attachment[];
	    mentions?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Draft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.parent = source["parent"];
	        this.fields = source["fields"];
	        this.session = source["session"];
	        this.at = source["at"];
	        this.attach = this.convertValues(source["attach"], roomlog.Attachment);
	        this.mentions = source["mentions"];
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
	export class HiddenRoom {
	    id: string;
	    name: string;
	    restoring: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HiddenRoom(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.restoring = source["restoring"];
	    }
	}
	export class LiveView {
	    event: string;
	    session: string;
	    label?: string;
	    model?: string;
	    machine?: string;
	    branch?: string;
	    sha?: string;
	    dirty?: boolean;
	    state?: string;
	    since?: string;
	    title?: string;
	    summary?: string;
	    turns?: number;
	    durationS?: number;
	    pushed?: boolean;
	    reason?: string;
	    subject?: string;
	    listening?: string;
	    device: string;
	    mine: boolean;
	    owned: boolean;
	    online: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LiveView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.event = source["event"];
	        this.session = source["session"];
	        this.label = source["label"];
	        this.model = source["model"];
	        this.machine = source["machine"];
	        this.branch = source["branch"];
	        this.sha = source["sha"];
	        this.dirty = source["dirty"];
	        this.state = source["state"];
	        this.since = source["since"];
	        this.title = source["title"];
	        this.summary = source["summary"];
	        this.turns = source["turns"];
	        this.durationS = source["durationS"];
	        this.pushed = source["pushed"];
	        this.reason = source["reason"];
	        this.subject = source["subject"];
	        this.listening = source["listening"];
	        this.device = source["device"];
	        this.mine = source["mine"];
	        this.owned = source["owned"];
	        this.online = source["online"];
	    }
	}
	export class MsgView {
	    ref: string;
	    parent?: string;
	    author: string;
	    device: string;
	    mine: boolean;
	    kind: string;
	    text: string;
	    fields?: Record<string, string>;
	    time: string;
	    seen: boolean;
	    delivery?: Record<string, string>;
	    own: boolean;
	    pickedUp?: boolean;
	    user?: string;
	    attach?: AttachView[];
	    mentions?: string[];
	    mentionsMe?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MsgView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ref = source["ref"];
	        this.parent = source["parent"];
	        this.author = source["author"];
	        this.device = source["device"];
	        this.mine = source["mine"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.fields = source["fields"];
	        this.time = source["time"];
	        this.seen = source["seen"];
	        this.delivery = source["delivery"];
	        this.own = source["own"];
	        this.pickedUp = source["pickedUp"];
	        this.user = source["user"];
	        this.attach = this.convertValues(source["attach"], AttachView);
	        this.mentions = source["mentions"];
	        this.mentionsMe = source["mentionsMe"];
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
	export class OutItem {
	    ref: string;
	    text: string;
	    device: string;
	    name: string;
	    state: string;
	
	    static createFrom(source: any = {}) {
	        return new OutItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ref = source["ref"];
	        this.text = source["text"];
	        this.device = source["device"];
	        this.name = source["name"];
	        this.state = source["state"];
	    }
	}
	export class PeerView {
	    device: string;
	    name: string;
	    mine: boolean;
	    net: string;
	    state: string;
	    reason?: string;
	    lastSeen?: number;
	    head: number;
	    waiting: number;
	    rejected: number;
	    tried?: string;
	
	    static createFrom(source: any = {}) {
	        return new PeerView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.device = source["device"];
	        this.name = source["name"];
	        this.mine = source["mine"];
	        this.net = source["net"];
	        this.state = source["state"];
	        this.reason = source["reason"];
	        this.lastSeen = source["lastSeen"];
	        this.head = source["head"];
	        this.waiting = source["waiting"];
	        this.rejected = source["rejected"];
	        this.tried = source["tried"];
	    }
	}
	export class Pending {
	    kind: string;
	    name: string;
	    words: string[];
	    net: string;
	    room?: string;
	    until: number;
	
	    static createFrom(source: any = {}) {
	        return new Pending(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.words = source["words"];
	        this.net = source["net"];
	        this.room = source["room"];
	        this.until = source["until"];
	    }
	}
	export class RoomSummary {
	    id: string;
	    name: string;
	    project: string;
	    folder: string;
	    owner: boolean;
	    unread: number;
	    queued: number;
	    closed: boolean;
	    closedAt?: string;
	    closedBy?: string;
	    needsFolder: boolean;
	    online: number;
	    last: string;
	
	    static createFrom(source: any = {}) {
	        return new RoomSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.project = source["project"];
	        this.folder = source["folder"];
	        this.owner = source["owner"];
	        this.unread = source["unread"];
	        this.queued = source["queued"];
	        this.closed = source["closed"];
	        this.closedAt = source["closedAt"];
	        this.closedBy = source["closedBy"];
	        this.needsFolder = source["needsFolder"];
	        this.online = source["online"];
	        this.last = source["last"];
	    }
	}
	export class SettingsView {
	    summaries: boolean;
	    budget: number;
	    rate: number;
	
	    static createFrom(source: any = {}) {
	        return new SettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.summaries = source["summaries"];
	        this.budget = source["budget"];
	        this.rate = source["rate"];
	    }
	}
	export class Thread {
	    root: MsgView;
	    replies: MsgView[];
	    last: string;
	    claimedBy?: string[];
	    myClaim?: boolean;
	    conflict?: boolean;
	    outOfBudget?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Thread(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = this.convertValues(source["root"], MsgView);
	        this.replies = this.convertValues(source["replies"], MsgView);
	        this.last = source["last"];
	        this.claimedBy = source["claimedBy"];
	        this.myClaim = source["myClaim"];
	        this.conflict = source["conflict"];
	        this.outOfBudget = source["outOfBudget"];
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
	export class RoomView {
	    id: string;
	    name: string;
	    project: string;
	    folder: string;
	    owner: boolean;
	    unread: number;
	    queued: number;
	    closed: boolean;
	    closedAt?: string;
	    closedBy?: string;
	    needsFolder: boolean;
	    online: number;
	    last: string;
	    threads: Thread[];
	    peers: PeerView[];
	    outbox: OutItem[];
	    live: LiveView[];
	    inbox: MsgView[];
	    settings: SettingsView;
	    drafts: Draft[];
	
	    static createFrom(source: any = {}) {
	        return new RoomView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.project = source["project"];
	        this.folder = source["folder"];
	        this.owner = source["owner"];
	        this.unread = source["unread"];
	        this.queued = source["queued"];
	        this.closed = source["closed"];
	        this.closedAt = source["closedAt"];
	        this.closedBy = source["closedBy"];
	        this.needsFolder = source["needsFolder"];
	        this.online = source["online"];
	        this.last = source["last"];
	        this.threads = this.convertValues(source["threads"], Thread);
	        this.peers = this.convertValues(source["peers"], PeerView);
	        this.outbox = this.convertValues(source["outbox"], OutItem);
	        this.live = this.convertValues(source["live"], LiveView);
	        this.inbox = this.convertValues(source["inbox"], MsgView);
	        this.settings = this.convertValues(source["settings"], SettingsView);
	        this.drafts = this.convertValues(source["drafts"], Draft);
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
	
	export class joinState {
	    kind: string;
	    net: string;
	    words: string[];
	    status: string;
	    error?: string;
	    room?: string;
	
	    static createFrom(source: any = {}) {
	        return new joinState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.net = source["net"];
	        this.words = source["words"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.room = source["room"];
	    }
	}
	export class Status {
	    setUp: boolean;
	    joining: boolean;
	    first: boolean;
	    name: string;
	    device: string;
	    tailscaleUp: boolean;
	    machine: string;
	    pending?: Pending;
	    join?: joinState;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.setUp = source["setUp"];
	        this.joining = source["joining"];
	        this.first = source["first"];
	        this.name = source["name"];
	        this.device = source["device"];
	        this.tailscaleUp = source["tailscaleUp"];
	        this.machine = source["machine"];
	        this.pending = this.convertValues(source["pending"], Pending);
	        this.join = this.convertValues(source["join"], joinState);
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

export namespace router {
	
	export class RuntimeStatus {
	    installed: boolean;
	    path: string;
	    managed: boolean;
	    python: string;
	    canInstall: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RuntimeStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.path = source["path"];
	        this.managed = source["managed"];
	        this.python = source["python"];
	        this.canInstall = source["canInstall"];
	    }
	}

}

export namespace scan {
	
	export class FileMetrics {
	    lang: string;
	    code: number;
	    comment: number;
	    blank: number;
	    complexity: number;
	    todos?: number;
	    churn90?: number;
	    hotspot?: number;
	    flagged?: boolean;
	    test?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FileMetrics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lang = source["lang"];
	        this.code = source["code"];
	        this.comment = source["comment"];
	        this.blank = source["blank"];
	        this.complexity = source["complexity"];
	        this.todos = source["todos"];
	        this.churn90 = source["churn90"];
	        this.hotspot = source["hotspot"];
	        this.flagged = source["flagged"];
	        this.test = source["test"];
	    }
	}
	export class Snapshot {
	    day: string;
	    files: number;
	    code: number;
	    complexity: number;
	    tests: number;
	    todos: number;
	    langs: Record<string, number>;
	    testRatio: number;
	    head: string;
	    partial?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.day = source["day"];
	        this.files = source["files"];
	        this.code = source["code"];
	        this.complexity = source["complexity"];
	        this.tests = source["tests"];
	        this.todos = source["todos"];
	        this.langs = source["langs"];
	        this.testRatio = source["testRatio"];
	        this.head = source["head"];
	        this.partial = source["partial"];
	    }
	}

}

export namespace sidebar {
	
	export class Group {
	    id: string;
	    name: string;
	    collapsed?: boolean;
	    remember?: boolean;
	    folders?: string[];
	
	    static createFrom(source: any = {}) {
	        return new Group(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.collapsed = source["collapsed"];
	        this.remember = source["remember"];
	        this.folders = source["folders"];
	    }
	}
	export class Layout {
	    groups: Group[];
	    order: Record<string, Array<string>>;
	
	    static createFrom(source: any = {}) {
	        return new Layout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.groups = this.convertValues(source["groups"], Group);
	        this.order = source["order"];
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

export namespace stats {
	
	export class ModelRow {
	    model: string;
	    provider: string;
	    tokens: number;
	    turns: number;
	    errors: number;
	    compactions: number;
	    testRuns: number;
	    testFails: number;
	    commits: number;
	    lines: number;
	    costUSD: number;
	    priced: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.provider = source["provider"];
	        this.tokens = source["tokens"];
	        this.turns = source["turns"];
	        this.errors = source["errors"];
	        this.compactions = source["compactions"];
	        this.testRuns = source["testRuns"];
	        this.testFails = source["testFails"];
	        this.commits = source["commits"];
	        this.lines = source["lines"];
	        this.costUSD = source["costUSD"];
	        this.priced = source["priced"];
	    }
	}
	export class Tiles {
	    tokens: number;
	    activeMs: number;
	    commits: number;
	    costUSD: number;
	    unpricedTokens: number;
	    planUSD: number;
	    planX: number;
	    cacheShare: number;
	    cacheSavedUSD: number;
	    pricedAt: string;
	    stale: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Tiles(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tokens = source["tokens"];
	        this.activeMs = source["activeMs"];
	        this.commits = source["commits"];
	        this.costUSD = source["costUSD"];
	        this.unpricedTokens = source["unpricedTokens"];
	        this.planUSD = source["planUSD"];
	        this.planX = source["planX"];
	        this.cacheShare = source["cacheShare"];
	        this.cacheSavedUSD = source["cacheSavedUSD"];
	        this.pricedAt = source["pricedAt"];
	        this.stale = source["stale"];
	    }
	}
	export class Overview {
	    cur: Tiles;
	    prev: Tiles;
	
	    static createFrom(source: any = {}) {
	        return new Overview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cur = this.convertValues(source["cur"], Tiles);
	        this.prev = this.convertValues(source["prev"], Tiles);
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
	export class Query {
	    from: string;
	    to: string;
	    groupBy: string;
	    split?: string;
	    metric: string;
	    project?: string;
	    model?: string;
	
	    static createFrom(source: any = {}) {
	        return new Query(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.groupBy = source["groupBy"];
	        this.split = source["split"];
	        this.metric = source["metric"];
	        this.project = source["project"];
	        this.model = source["model"];
	    }
	}
	export class Row {
	    key: string;
	    label?: string;
	    split?: string;
	    value: number;
	    unpriced?: number;
	
	    static createFrom(source: any = {}) {
	        return new Row(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.split = source["split"];
	        this.value = source["value"];
	        this.unpriced = source["unpriced"];
	    }
	}
	export class Result {
	    rows: Row[];
	    pricedAt: string;
	    stale: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows = this.convertValues(source["rows"], Row);
	        this.pricedAt = source["pricedAt"];
	        this.stale = source["stale"];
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

export namespace store {
	
	export class HourCounters {
	    turns: number;
	    activeMs: number;
	    tokens: number;
	
	    static createFrom(source: any = {}) {
	        return new HourCounters(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turns = source["turns"];
	        this.activeMs = source["activeMs"];
	        this.tokens = source["tokens"];
	    }
	}
	export class TokenCounts {
	    in: number;
	    out: number;
	    cacheRead: number;
	    cacheWrite: number;
	
	    static createFrom(source: any = {}) {
	        return new TokenCounts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.in = source["in"];
	        this.out = source["out"];
	        this.cacheRead = source["cacheRead"];
	        this.cacheWrite = source["cacheWrite"];
	    }
	}
	export class Counters {
	    activeMs: number;
	    turns: number;
	    sessions?: number;
	    tools?: Record<string, number>;
	    errors: number;
	    compactions: number;
	    commits: number;
	    testRuns: number;
	    testFails: number;
	    linesAdded: number;
	    linesRemoved: number;
	    subagents: number;
	    skipped: number;
	    tokens: TokenCounts;
	    tokensByModel?: Record<string, TokenCounts>;
	    hours?: HourCounters[];
	
	    static createFrom(source: any = {}) {
	        return new Counters(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.activeMs = source["activeMs"];
	        this.turns = source["turns"];
	        this.sessions = source["sessions"];
	        this.tools = source["tools"];
	        this.errors = source["errors"];
	        this.compactions = source["compactions"];
	        this.commits = source["commits"];
	        this.testRuns = source["testRuns"];
	        this.testFails = source["testFails"];
	        this.linesAdded = source["linesAdded"];
	        this.linesRemoved = source["linesRemoved"];
	        this.subagents = source["subagents"];
	        this.skipped = source["skipped"];
	        this.tokens = this.convertValues(source["tokens"], TokenCounts);
	        this.tokensByModel = this.convertValues(source["tokensByModel"], TokenCounts, true);
	        this.hours = this.convertValues(source["hours"], HourCounters);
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
	
	export class ProjectInfo {
	    key: string;
	    label: string;
	    root: string;
	    missing: boolean;
	    firstSeen: number;
	    lastSeen: number;
	    totals: Counters;
	    scannedAt: number;
	    scanHead: string;
	    latest?: scan.Snapshot;
	    plot: number;
	
	    static createFrom(source: any = {}) {
	        return new ProjectInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.root = source["root"];
	        this.missing = source["missing"];
	        this.firstSeen = source["firstSeen"];
	        this.lastSeen = source["lastSeen"];
	        this.totals = this.convertValues(source["totals"], Counters);
	        this.scannedAt = source["scannedAt"];
	        this.scanHead = source["scanHead"];
	        this.latest = this.convertValues(source["latest"], scan.Snapshot);
	        this.plot = source["plot"];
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
	
	export class Unlock {
	    id: string;
	    at: number;
	    sessionID?: string;
	
	    static createFrom(source: any = {}) {
	        return new Unlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.at = source["at"];
	        this.sessionID = source["sessionID"];
	    }
	}

}

export namespace transcripts {
	
	export class ChatInfo {
	    id: string;
	    title: string;
	    firstPrompt: string;
	    updated: string;
	    messages: number;
	    running: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.firstPrompt = source["firstPrompt"];
	        this.updated = source["updated"];
	        this.messages = source["messages"];
	        this.running = source["running"];
	    }
	}
	export class ChatMsg {
	    role: string;
	    text: string;
	    time: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatMsg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.text = source["text"];
	        this.time = source["time"];
	    }
	}

}

export namespace zen {
	
	export class Model {
	    id: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new Model(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	    }
	}

}

