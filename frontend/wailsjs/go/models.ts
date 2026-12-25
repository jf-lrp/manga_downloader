export namespace main {
	
	export class FolderEntry {
	    name: string;
	    path: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new FolderEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.count = source["count"];
	    }
	}
	export class JobOptions {
	    outputDir: string;
	    minKB: number;
	    minWidth: number;
	    minHeight: number;
	    types: string[];
	    showBrowser: boolean;
	    folderMode: string;
	    convertWebP: boolean;
	    packCBZ: boolean;
	    versions: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new JobOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputDir = source["outputDir"];
	        this.minKB = source["minKB"];
	        this.minWidth = source["minWidth"];
	        this.minHeight = source["minHeight"];
	        this.types = source["types"];
	        this.showBrowser = source["showBrowser"];
	        this.folderMode = source["folderMode"];
	        this.convertWebP = source["convertWebP"];
	        this.packCBZ = source["packCBZ"];
	        this.versions = source["versions"];
	    }
	}

}

export namespace settings {
	
	export class Settings {
	    workers: number;
	    browserPath: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workers = source["workers"];
	        this.browserPath = source["browserPath"];
	    }
	}

}

export namespace sites {
	
	export class SeriesItem {
	    kind: string;
	    number: string;
	    label: string;
	    title?: string;
	    group?: string;
	    lang?: string;
	    language?: string;
	    type?: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new SeriesItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.number = source["number"];
	        this.label = source["label"];
	        this.title = source["title"];
	        this.group = source["group"];
	        this.lang = source["lang"];
	        this.language = source["language"];
	        this.type = source["type"];
	        this.url = source["url"];
	    }
	}
	export class SeriesInfo {
	    site: string;
	    title: string;
	    url: string;
	    chapters: SeriesItem[];
	    volumes: SeriesItem[];
	    warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new SeriesInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.site = source["site"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.chapters = this.convertValues(source["chapters"], SeriesItem);
	        this.volumes = this.convertValues(source["volumes"], SeriesItem);
	        this.warning = source["warning"];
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

