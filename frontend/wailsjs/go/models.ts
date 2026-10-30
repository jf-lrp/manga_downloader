export namespace main {
	
	export class JobOptions {
	    outputDir: string;
	    minKB: number;
	    minWidth: number;
	    minHeight: number;
	    types: string[];
	    cssBackgrounds: boolean;
	    showBrowser: boolean;
	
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
	        this.cssBackgrounds = source["cssBackgrounds"];
	        this.showBrowser = source["showBrowser"];
	    }
	}

}

