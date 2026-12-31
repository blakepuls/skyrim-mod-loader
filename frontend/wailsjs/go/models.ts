export namespace main {
	
	export class AppConfig {
	    gamePath: string;
	    modsDir: string;
	    skseExe: string;
	    profilesDir: string;
	    vfsLogFull: boolean;
	    nexusApiKey: string;
	
	    static createFrom(source: any = {}) {
	        return new AppConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gamePath = source["gamePath"];
	        this.modsDir = source["modsDir"];
	        this.skseExe = source["skseExe"];
	        this.profilesDir = source["profilesDir"];
	        this.vfsLogFull = source["vfsLogFull"];
	        this.nexusApiKey = source["nexusApiKey"];
	    }
	}
	export class ConflictFile {
	    virtualPath: string;
	    winnerMod: string;
	    loserMods: string[];
	
	    static createFrom(source: any = {}) {
	        return new ConflictFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.virtualPath = source["virtualPath"];
	        this.winnerMod = source["winnerMod"];
	        this.loserMods = source["loserMods"];
	    }
	}
	export class DropResult {
	    kind: string;
	    modName?: string;
	    path?: string;
	    fomod?: modinstall.FomodConfig;
	
	    static createFrom(source: any = {}) {
	        return new DropResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.modName = source["modName"];
	        this.path = source["path"];
	        this.fomod = this.convertValues(source["fomod"], modinstall.FomodConfig);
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
	export class EnbSeriesSetup {
	    installed: boolean;
	    deployed: boolean;
	    directInstalled: boolean;
	    gamePath: string;
	    itemName: string;
	    version: string;
	    downloadUrl: string;
	    files: string[];
	    note: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new EnbSeriesSetup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.deployed = source["deployed"];
	        this.directInstalled = source["directInstalled"];
	        this.gamePath = source["gamePath"];
	        this.itemName = source["itemName"];
	        this.version = source["version"];
	        this.downloadUrl = source["downloadUrl"];
	        this.files = source["files"];
	        this.note = source["note"];
	        this.error = source["error"];
	    }
	}
	export class GameIniFiles {
	    skyrim: string;
	    prefs: string;
	
	    static createFrom(source: any = {}) {
	        return new GameIniFiles(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skyrim = source["skyrim"];
	        this.prefs = source["prefs"];
	    }
	}
	export class SettingOption {
	    label: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new SettingOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.value = source["value"];
	    }
	}
	export class GameSetting {
	    id: string;
	    label: string;
	    help?: string;
	    group: string;
	    type: string;
	    value: string;
	    default: string;
	    unit?: string;
	    options?: SettingOption[];
	    min?: number;
	    max?: number;
	
	    static createFrom(source: any = {}) {
	        return new GameSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.help = source["help"];
	        this.group = source["group"];
	        this.type = source["type"];
	        this.value = source["value"];
	        this.default = source["default"];
	        this.unit = source["unit"];
	        this.options = this.convertValues(source["options"], SettingOption);
	        this.min = source["min"];
	        this.max = source["max"];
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
	export class GenOutput {
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new GenOutput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class InstallProgress {
	    id: string;
	    title: string;
	    phase: string;
	    message: string;
	    current: number;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new InstallProgress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.phase = source["phase"];
	        this.message = source["message"];
	        this.current = source["current"];
	        this.total = source["total"];
	    }
	}
	export class InstallableTool {
	    kind: string;
	    name: string;
	    source: string;
	    installed: boolean;
	    toolId?: string;
	    exe?: string;
	    useVfs: boolean;
	    nexusPage?: string;
	
	    static createFrom(source: any = {}) {
	        return new InstallableTool(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.installed = source["installed"];
	        this.toolId = source["toolId"];
	        this.exe = source["exe"];
	        this.useVfs = source["useVfs"];
	        this.nexusPage = source["nexusPage"];
	    }
	}
	export class LoadOrderEntry {
	    name: string;
	    isMaster: boolean;
	    isLight: boolean;
	    locked: boolean;
	    missing?: string[];
	
	    static createFrom(source: any = {}) {
	        return new LoadOrderEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.isMaster = source["isMaster"];
	        this.isLight = source["isLight"];
	        this.locked = source["locked"];
	        this.missing = source["missing"];
	    }
	}
	export class MissingMod {
	    name: string;
	    neededBy: string[];
	    detail?: string;
	    url?: string;
	
	    static createFrom(source: any = {}) {
	        return new MissingMod(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.neededBy = source["neededBy"];
	        this.detail = source["detail"];
	        this.url = source["url"];
	    }
	}
	export class Mod {
	    id: string;
	    name: string;
	    enabled: boolean;
	    priority: number;
	    path: string;
	    fileCount: number;
	    conflictCount: number;
	    source?: string;
	    version?: string;
	    modId?: number;
	    category?: string;
	    updateAvailable: boolean;
	    fomod?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Mod(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.enabled = source["enabled"];
	        this.priority = source["priority"];
	        this.path = source["path"];
	        this.fileCount = source["fileCount"];
	        this.conflictCount = source["conflictCount"];
	        this.source = source["source"];
	        this.version = source["version"];
	        this.modId = source["modId"];
	        this.category = source["category"];
	        this.updateAvailable = source["updateAvailable"];
	        this.fomod = source["fomod"];
	    }
	}
	export class NexusStatus {
	    hasKey: boolean;
	    valid: boolean;
	    userName?: string;
	    isPremium: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new NexusStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasKey = source["hasKey"];
	        this.valid = source["valid"];
	        this.userName = source["userName"];
	        this.isPremium = source["isPremium"];
	        this.error = source["error"];
	    }
	}
	export class NxmHandlerStatus {
	    registered: boolean;
	    executable: string;
	    command: string;
	    forwardAddress: string;
	    logPath: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new NxmHandlerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.registered = source["registered"];
	        this.executable = source["executable"];
	        this.command = source["command"];
	        this.forwardAddress = source["forwardAddress"];
	        this.logPath = source["logPath"];
	        this.error = source["error"];
	    }
	}
	export class OverwriteInfo {
	    path: string;
	    linkPath: string;
	    genOutputs: GenOutput[];
	    fileCount: number;
	    empty: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OverwriteInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.linkPath = source["linkPath"];
	        this.genOutputs = this.convertValues(source["genOutputs"], GenOutput);
	        this.fileCount = source["fileCount"];
	        this.empty = source["empty"];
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
	export class PackCommitResult {
	    committed: boolean;
	    hash?: string;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new PackCommitResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.committed = source["committed"];
	        this.hash = source["hash"];
	        this.message = source["message"];
	    }
	}
	export class PackVcsState {
	    head: string;
	    branch: string;
	    detached: boolean;
	    branches: vcs.BranchInfo[];
	
	    static createFrom(source: any = {}) {
	        return new PackVcsState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.head = source["head"];
	        this.branch = source["branch"];
	        this.detached = source["detached"];
	        this.branches = this.convertValues(source["branches"], vcs.BranchInfo);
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
	    isActive: boolean;
	    lastMode: string;
	    hasBackground: boolean;
	    modsEnabled: number;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.isActive = source["isActive"];
	        this.lastMode = source["lastMode"];
	        this.hasBackground = source["hasBackground"];
	        this.modsEnabled = source["modsEnabled"];
	    }
	}
	export class ReconfigurePlan {
	    archivePath: string;
	    fomod?: modinstall.FomodConfig;
	    currentSelection: string[];
	
	    static createFrom(source: any = {}) {
	        return new ReconfigurePlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.archivePath = source["archivePath"];
	        this.fomod = this.convertValues(source["fomod"], modinstall.FomodConfig);
	        this.currentSelection = source["currentSelection"];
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
	export class RootFileEntry {
	    name: string;
	    class: string;
	    owner?: string;
	    isDir: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RootFileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.class = source["class"];
	        this.owner = source["owner"];
	        this.isDir = source["isDir"];
	    }
	}
	export class RootMod {
	    id: string;
	    name: string;
	    enabled: boolean;
	    fileCount: number;
	    locked?: boolean;
	    system?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RootMod(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.enabled = source["enabled"];
	        this.fileCount = source["fileCount"];
	        this.locked = source["locked"];
	        this.system = source["system"];
	    }
	}
	
	export class SkseSetup {
	    installed: boolean;
	    deployed: boolean;
	    loaderPath: string;
	    detected: boolean;
	    gameVersion: string;
	    branch: string;
	    recommendedBuild: string;
	    downloadUrl: string;
	    note: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new SkseSetup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.deployed = source["deployed"];
	        this.loaderPath = source["loaderPath"];
	        this.detected = source["detected"];
	        this.gameVersion = source["gameVersion"];
	        this.branch = source["branch"];
	        this.recommendedBuild = source["recommendedBuild"];
	        this.downloadUrl = source["downloadUrl"];
	        this.note = source["note"];
	        this.error = source["error"];
	    }
	}
	export class SortResult {
	    count: number;
	    messages: string[];
	    missing: MissingMod[];
	
	    static createFrom(source: any = {}) {
	        return new SortResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.count = source["count"];
	        this.messages = source["messages"];
	        this.missing = this.convertValues(source["missing"], MissingMod);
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
	export class StagedMod {
	    path: string;
	    file: string;
	    name: string;
	    kind: string;
	    installed: boolean;
	    steps: number;
	    defaultSel: string[];
	    err?: string;
	
	    static createFrom(source: any = {}) {
	        return new StagedMod(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.file = source["file"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.installed = source["installed"];
	        this.steps = source["steps"];
	        this.defaultSel = source["defaultSel"];
	        this.err = source["err"];
	    }
	}
	export class ToolView {
	    id: string;
	    name: string;
	    kind: string;
	    exe: string;
	    args: string;
	    workingDir: string;
	    useVfs: boolean;
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ToolView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.exe = source["exe"];
	        this.args = source["args"];
	        this.workingDir = source["workingDir"];
	        this.useVfs = source["useVfs"];
	        this.missing = source["missing"];
	    }
	}
	export class VfsStatus {
	    state: string;
	    injectedPids: number[];
	    errorMessage?: string;
	    scanError?: string;
	    injectionMode: string;
	    pluginStaged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VfsStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.injectedPids = source["injectedPids"];
	        this.errorMessage = source["errorMessage"];
	        this.scanError = source["scanError"];
	        this.injectionMode = source["injectionMode"];
	        this.pluginStaged = source["pluginStaged"];
	    }
	}

}

export namespace modinstall {
	
	export class FlagRule {
	    name: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new FlagRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.value = source["value"];
	    }
	}
	export class DepExpr {
	    operator: string;
	    flags: FlagRule[];
	
	    static createFrom(source: any = {}) {
	        return new DepExpr(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operator = source["operator"];
	        this.flags = this.convertValues(source["flags"], FlagRule);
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
	
	export class TypePattern {
	    deps: DepExpr;
	    type: string;
	
	    static createFrom(source: any = {}) {
	        return new TypePattern(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deps = this.convertValues(source["deps"], DepExpr);
	        this.type = source["type"];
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
	export class FomodPlugin {
	    id: string;
	    name: string;
	    description: string;
	    image?: string;
	    typeName: string;
	    defaultType?: string;
	    typePatterns?: TypePattern[];
	    setFlags?: FlagRule[];
	
	    static createFrom(source: any = {}) {
	        return new FomodPlugin(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.image = source["image"];
	        this.typeName = source["typeName"];
	        this.defaultType = source["defaultType"];
	        this.typePatterns = this.convertValues(source["typePatterns"], TypePattern);
	        this.setFlags = this.convertValues(source["setFlags"], FlagRule);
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
	export class FomodGroup {
	    name: string;
	    type: string;
	    plugins: FomodPlugin[];
	
	    static createFrom(source: any = {}) {
	        return new FomodGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.plugins = this.convertValues(source["plugins"], FomodPlugin);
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
	export class FomodStep {
	    name: string;
	    groups: FomodGroup[];
	    visible?: DepExpr;
	
	    static createFrom(source: any = {}) {
	        return new FomodStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.groups = this.convertValues(source["groups"], FomodGroup);
	        this.visible = this.convertValues(source["visible"], DepExpr);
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
	export class FomodConfig {
	    moduleName: string;
	    moduleImage?: string;
	    steps: FomodStep[];
	
	    static createFrom(source: any = {}) {
	        return new FomodConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.moduleName = source["moduleName"];
	        this.moduleImage = source["moduleImage"];
	        this.steps = this.convertValues(source["steps"], FomodStep);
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
	
	
	
	export class Inspection {
	    kind: string;
	    suggestedId: string;
	    fomod?: FomodConfig;
	
	    static createFrom(source: any = {}) {
	        return new Inspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.suggestedId = source["suggestedId"];
	        this.fomod = this.convertValues(source["fomod"], FomodConfig);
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

export namespace modmeta {
	
	export class HashRef {
	    algo: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new HashRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.algo = source["algo"];
	        this.value = source["value"];
	    }
	}
	export class Meta {
	    id: string;
	    name: string;
	    source: string;
	    gameDomain?: string;
	    modId?: number;
	    fileId?: number;
	    version?: string;
	    author?: string;
	    category?: string;
	    archiveName?: string;
	    archiveHash?: HashRef;
	    archiveSize?: number;
	    fomodSelection?: string[];
	    // Go type: time
	    installedAt: any;
	    // Go type: time
	    updatedAt?: any;
	    latestFileId?: number;
	    latestVersion?: string;
	    // Go type: time
	    checkedAt?: any;
	    endorsed?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Meta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.gameDomain = source["gameDomain"];
	        this.modId = source["modId"];
	        this.fileId = source["fileId"];
	        this.version = source["version"];
	        this.author = source["author"];
	        this.category = source["category"];
	        this.archiveName = source["archiveName"];
	        this.archiveHash = this.convertValues(source["archiveHash"], HashRef);
	        this.archiveSize = source["archiveSize"];
	        this.fomodSelection = source["fomodSelection"];
	        this.installedAt = this.convertValues(source["installedAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.latestFileId = source["latestFileId"];
	        this.latestVersion = source["latestVersion"];
	        this.checkedAt = this.convertValues(source["checkedAt"], null);
	        this.endorsed = source["endorsed"];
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

export namespace vcs {
	
	export class BranchInfo {
	    name: string;
	    hash: string;
	    current: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BranchInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.hash = source["hash"];
	        this.current = source["current"];
	    }
	}
	export class CommitInfo {
	    hash: string;
	    parent: string;
	    message: string;
	    // Go type: time
	    time: any;
	
	    static createFrom(source: any = {}) {
	        return new CommitInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hash = source["hash"];
	        this.parent = source["parent"];
	        this.message = source["message"];
	        this.time = this.convertValues(source["time"], null);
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
	export class CompChange {
	    kind: string;
	    id: string;
	    change: string;
	
	    static createFrom(source: any = {}) {
	        return new CompChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.change = source["change"];
	    }
	}
	export class DiffResult {
	    components: CompChange[];
	    pluginsChanged: boolean;
	    backgroundChanged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DiffResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.components = this.convertValues(source["components"], CompChange);
	        this.pluginsChanged = source["pluginsChanged"];
	        this.backgroundChanged = source["backgroundChanged"];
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
	export class GCResult {
	    objects: number;
	    commits: number;
	
	    static createFrom(source: any = {}) {
	        return new GCResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.objects = source["objects"];
	        this.commits = source["commits"];
	    }
	}
	export class MergeResult {
	    target: string;
	    hash: string;
	    fastForward: boolean;
	    alreadyMerged: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MergeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.hash = source["hash"];
	        this.fastForward = source["fastForward"];
	        this.alreadyMerged = source["alreadyMerged"];
	    }
	}

}

export namespace vfs {
	
	export class HookLog {
	    logPath: string;
	    exists: boolean;
	    attached: boolean;
	    pid: number;
	    processPath: string;
	    mapLoaded: boolean;
	    hooksInstalled: boolean;
	    ready: boolean;
	    detached: boolean;
	    redirectCount: number;
	    recentRedirects: string[];
	
	    static createFrom(source: any = {}) {
	        return new HookLog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.logPath = source["logPath"];
	        this.exists = source["exists"];
	        this.attached = source["attached"];
	        this.pid = source["pid"];
	        this.processPath = source["processPath"];
	        this.mapLoaded = source["mapLoaded"];
	        this.hooksInstalled = source["hooksInstalled"];
	        this.ready = source["ready"];
	        this.detached = source["detached"];
	        this.redirectCount = source["redirectCount"];
	        this.recentRedirects = source["recentRedirects"];
	    }
	}

}

