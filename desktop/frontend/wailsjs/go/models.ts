export namespace bridge {

	export class LocalIdentityInfo {
	    deviceId: string;
	    shortFingerprint: string;
	    publicKeyB64: string;
	    certSha256: string;
	    name: string;
	    os: string;
	    port: number;
	    endpoints: string[];

	    static createFrom(source: any = {}) {
	        return new LocalIdentityInfo(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.shortFingerprint = source["shortFingerprint"];
	        this.publicKeyB64 = source["publicKeyB64"];
	        this.certSha256 = source["certSha256"];
	        this.name = source["name"];
	        this.os = source["os"];
	        this.port = source["port"];
	        this.endpoints = source["endpoints"];
	    }
	}
	export class QRResult {
	    payload: pairing.QRPayload;
	    uri: string;

	    static createFrom(source: any = {}) {
	        return new QRResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.payload = this.convertValues(source["payload"], pairing.QRPayload);
	        this.uri = source["uri"];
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

export namespace browse {

	export class RemoteEntry {
	    name: string;
	    relPath: string;
	    isDir: boolean;
	    sizeBytes: number;
	    modifiedAt: number;

	    static createFrom(source: any = {}) {
	        return new RemoteEntry(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.relPath = source["relPath"];
	        this.isDir = source["isDir"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modifiedAt = source["modifiedAt"];
	    }
	}
	export class RemoteFolderListing {
	    folderId: string;
	    folderName: string;
	    subPath: string;
	    entries: RemoteEntry[];

	    static createFrom(source: any = {}) {
	        return new RemoteFolderListing(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folderId = source["folderId"];
	        this.folderName = source["folderName"];
	        this.subPath = source["subPath"];
	        this.entries = this.convertValues(source["entries"], RemoteEntry);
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
	export class RemoteFolderRoot {
	    id: string;
	    name: string;
	    readOnly: boolean;

	    static createFrom(source: any = {}) {
	        return new RemoteFolderRoot(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.readOnly = source["readOnly"];
	    }
	}

}

export namespace discovery {

	export class DiagnosticReport {
	    address: string;
	    tcpReachable: boolean;
	    tcpLatencyMs: number;
	    tls13Verified: boolean;
	    peerId?: string;
	    peerName?: string;
	    certSha256?: string;
	    error?: string;

	    static createFrom(source: any = {}) {
	        return new DiagnosticReport(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.address = source["address"];
	        this.tcpReachable = source["tcpReachable"];
	        this.tcpLatencyMs = source["tcpLatencyMs"];
	        this.tls13Verified = source["tls13Verified"];
	        this.peerId = source["peerId"];
	        this.peerName = source["peerName"];
	        this.certSha256 = source["certSha256"];
	        this.error = source["error"];
	    }
	}
	export class DiscoveredPeer {
	    deviceId: string;
	    shortId: string;
	    name: string;
	    os: string;
	    publicKeyB64?: string;
	    certSha256?: string;
	    addresses: string[];
	    port: number;
	    source: string;
	    transport?: string;
	    online: boolean;
	    lastSeenAt: number;
	    latencyMs?: number;

	    static createFrom(source: any = {}) {
	        return new DiscoveredPeer(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.shortId = source["shortId"];
	        this.name = source["name"];
	        this.os = source["os"];
	        this.publicKeyB64 = source["publicKeyB64"];
	        this.certSha256 = source["certSha256"];
	        this.addresses = source["addresses"];
	        this.port = source["port"];
	        this.source = source["source"];
	        this.transport = source["transport"];
	        this.online = source["online"];
	        this.lastSeenAt = source["lastSeenAt"];
	        this.latencyMs = source["latencyMs"];
	    }
	}

}

export namespace extapi {

	export class Config {
	    endpoint: string;
	    port: number;
	    token: string;
	    running: boolean;

	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.endpoint = source["endpoint"];
	        this.port = source["port"];
	        this.token = source["token"];
	        this.running = source["running"];
	    }
	}

}

export namespace intel {

	export class AnalysisResult {
	    urls: string[];
	    emails: string[];
	    phones: string[];
	    dates: string[];
	    suggestedTags: string[];
	    summary: string;

	    static createFrom(source: any = {}) {
	        return new AnalysisResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.urls = source["urls"];
	        this.emails = source["emails"];
	        this.phones = source["phones"];
	        this.dates = source["dates"];
	        this.suggestedTags = source["suggestedTags"];
	        this.summary = source["summary"];
	    }
	}

}

export namespace pairing {

	export class PairResponse {
	    deviceId: string;
	    name: string;
	    os: string;
	    publicKeyB64: string;
	    certSha256: string;
	    nonce: string;
	    sas: string;
	    autoApproved: boolean;
	    sessionId: string;

	    static createFrom(source: any = {}) {
	        return new PairResponse(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.name = source["name"];
	        this.os = source["os"];
	        this.publicKeyB64 = source["publicKeyB64"];
	        this.certSha256 = source["certSha256"];
	        this.nonce = source["nonce"];
	        this.sas = source["sas"];
	        this.autoApproved = source["autoApproved"];
	        this.sessionId = source["sessionId"];
	    }
	}
	export class PendingSession {
	    sessionId: string;
	    peer: storage.TrustedDevice;
	    sas: string;
	    peerNonce: string;
	    localNonce: string;
	    createdAt: number;
	    expiresAt: number;
	    confirmed: boolean;

	    static createFrom(source: any = {}) {
	        return new PendingSession(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.peer = this.convertValues(source["peer"], storage.TrustedDevice);
	        this.sas = source["sas"];
	        this.peerNonce = source["peerNonce"];
	        this.localNonce = source["localNonce"];
	        this.createdAt = source["createdAt"];
	        this.expiresAt = source["expiresAt"];
	        this.confirmed = source["confirmed"];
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
	export class QRPayload {
	    v: number;
	    deviceId: string;
	    name: string;
	    os: string;
	    publicKeyB64: string;
	    certSha256: string;
	    endpoints: string[];
	    nonce: string;
	    expiresAt: number;

	    static createFrom(source: any = {}) {
	        return new QRPayload(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.v = source["v"];
	        this.deviceId = source["deviceId"];
	        this.name = source["name"];
	        this.os = source["os"];
	        this.publicKeyB64 = source["publicKeyB64"];
	        this.certSha256 = source["certSha256"];
	        this.endpoints = source["endpoints"];
	        this.nonce = source["nonce"];
	        this.expiresAt = source["expiresAt"];
	    }
	}

}

export namespace relay {

	export class Status {
	    enabled: boolean;
	    relayUrl: string;
	    connected: boolean;
	    lastError?: string;
	    connectedAt?: number;

	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.relayUrl = source["relayUrl"];
	        this.connected = source["connected"];
	        this.lastError = source["lastError"];
	        this.connectedAt = source["connectedAt"];
	    }
	}

}

export namespace storage {

	export class ApprovedFolder {
	    id: string;
	    name: string;
	    localPath: string;
	    readOnly: boolean;
	    allowedDevices: string[];
	    createdAt: number;

	    static createFrom(source: any = {}) {
	        return new ApprovedFolder(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.localPath = source["localPath"];
	        this.readOnly = source["readOnly"];
	        this.allowedDevices = source["allowedDevices"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class AuditLogEntry {
	    id: number;
	    eventType: string;
	    actorDeviceId: string;
	    summary: string;
	    severity: string;
	    createdAt: number;

	    static createFrom(source: any = {}) {
	        return new AuditLogEntry(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.eventType = source["eventType"];
	        this.actorDeviceId = source["actorDeviceId"];
	        this.summary = source["summary"];
	        this.severity = source["severity"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class AutomationRule {
	    id: string;
	    name: string;
	    description: string;
	    enabled: boolean;
	    requireConfirm: boolean;
	    triggerType: string;
	    condDeviceId: string;
	    condKind: string;
	    condContains: string;
	    condTag: string;
	    actionType: string;
	    actionParam: string;
	    createdAt: number;
	    updatedAt: number;

	    static createFrom(source: any = {}) {
	        return new AutomationRule(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.enabled = source["enabled"];
	        this.requireConfirm = source["requireConfirm"];
	        this.triggerType = source["triggerType"];
	        this.condDeviceId = source["condDeviceId"];
	        this.condKind = source["condKind"];
	        this.condContains = source["condContains"];
	        this.condTag = source["condTag"];
	        this.actionType = source["actionType"];
	        this.actionParam = source["actionParam"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class AutomationRun {
	    id: string;
	    ruleId: string;
	    ruleName: string;
	    triggerType: string;
	    targetId: string;
	    targetRef: string;
	    actionType: string;
	    actionParam: string;
	    status: string;
	    summary: string;
	    errorMsg?: string;
	    createdAt: number;

	    static createFrom(source: any = {}) {
	        return new AutomationRun(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.ruleId = source["ruleId"];
	        this.ruleName = source["ruleName"];
	        this.triggerType = source["triggerType"];
	        this.targetId = source["targetId"];
	        this.targetRef = source["targetRef"];
	        this.actionType = source["actionType"];
	        this.actionParam = source["actionParam"];
	        this.status = source["status"];
	        this.summary = source["summary"];
	        this.errorMsg = source["errorMsg"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class ClipboardEntry {
	    id: string;
	    peerDeviceId: string;
	    peerName: string;
	    direction: string;
	    contentType: string;
	    content: string;
	    sha256: string;
	    createdAt: number;

	    static createFrom(source: any = {}) {
	        return new ClipboardEntry(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.peerDeviceId = source["peerDeviceId"];
	        this.peerName = source["peerName"];
	        this.direction = source["direction"];
	        this.contentType = source["contentType"];
	        this.content = source["content"];
	        this.sha256 = source["sha256"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class HandoffPackage {
	    id: string;
	    direction: string;
	    contentType: string;
	    sourceDeviceId: string;
	    sourceDeviceName: string;
	    destinationDeviceId: string;
	    title: string;
	    url: string;
	    selectedText: string;
	    note: string;
	    fileRef: string;
	    tags: string[];
	    status: string;
	    createdAt: number;
	    updatedAt: number;

	    static createFrom(source: any = {}) {
	        return new HandoffPackage(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.direction = source["direction"];
	        this.contentType = source["contentType"];
	        this.sourceDeviceId = source["sourceDeviceId"];
	        this.sourceDeviceName = source["sourceDeviceName"];
	        this.destinationDeviceId = source["destinationDeviceId"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.selectedText = source["selectedText"];
	        this.note = source["note"];
	        this.fileRef = source["fileRef"];
	        this.tags = source["tags"];
	        this.status = source["status"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class InboxFilter {
	    query: string;
	    kind: string;
	    deviceId: string;
	    tag: string;
	    view: string;
	    limit: number;

	    static createFrom(source: any = {}) {
	        return new InboxFilter(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.query = source["query"];
	        this.kind = source["kind"];
	        this.deviceId = source["deviceId"];
	        this.tag = source["tag"];
	        this.view = source["view"];
	        this.limit = source["limit"];
	    }
	}
	export class InboxItem {
	    id: string;
	    kind: string;
	    title: string;
	    body: string;
	    relPath: string;
	    localPath: string;
	    sha256: string;
	    mimeType: string;
	    sizeBytes: number;
	    sourceDeviceId: string;
	    sourceDeviceName: string;
	    sourceApp: string;
	    transferId: string;
	    tags: string[];
	    pinned: boolean;
	    archived: boolean;
	    deletedAt?: number;
	    createdAt: number;
	    updatedAt: number;

	    static createFrom(source: any = {}) {
	        return new InboxItem(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.body = source["body"];
	        this.relPath = source["relPath"];
	        this.localPath = source["localPath"];
	        this.sha256 = source["sha256"];
	        this.mimeType = source["mimeType"];
	        this.sizeBytes = source["sizeBytes"];
	        this.sourceDeviceId = source["sourceDeviceId"];
	        this.sourceDeviceName = source["sourceDeviceName"];
	        this.sourceApp = source["sourceApp"];
	        this.transferId = source["transferId"];
	        this.tags = source["tags"];
	        this.pinned = source["pinned"];
	        this.archived = source["archived"];
	        this.deletedAt = source["deletedAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class SearchQuery {
	    query: string;
	    sourceType: string;
	    deviceId: string;
	    limit: number;

	    static createFrom(source: any = {}) {
	        return new SearchQuery(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.query = source["query"];
	        this.sourceType = source["sourceType"];
	        this.deviceId = source["deviceId"];
	        this.limit = source["limit"];
	    }
	}
	export class SearchResult {
	    id: string;
	    sourceType: string;
	    kind: string;
	    title: string;
	    snippet: string;
	    deviceId: string;
	    deviceName: string;
	    tags: string;
	    targetRef: string;
	    createdAt: number;
	    score: number;

	    static createFrom(source: any = {}) {
	        return new SearchResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.sourceType = source["sourceType"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.snippet = source["snippet"];
	        this.deviceId = source["deviceId"];
	        this.deviceName = source["deviceName"];
	        this.tags = source["tags"];
	        this.targetRef = source["targetRef"];
	        this.createdAt = source["createdAt"];
	        this.score = source["score"];
	    }
	}
	export class Settings {
	    deviceName: string;
	    downloadDir: string;
	    port: number;
	    conflictPolicy: string;
	    autoAcceptTrusted: boolean;
	    clipboardSync: boolean;
	    quietMode: boolean;
	    launchAtStartup: boolean;
	    excludedClipboardApps: string[];
	    remoteRelayEnabled: boolean;
	    relayServerUrl: string;

	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceName = source["deviceName"];
	        this.downloadDir = source["downloadDir"];
	        this.port = source["port"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.autoAcceptTrusted = source["autoAcceptTrusted"];
	        this.clipboardSync = source["clipboardSync"];
	        this.quietMode = source["quietMode"];
	        this.launchAtStartup = source["launchAtStartup"];
	        this.excludedClipboardApps = source["excludedClipboardApps"];
	        this.remoteRelayEnabled = source["remoteRelayEnabled"];
	        this.relayServerUrl = source["relayServerUrl"];
	    }
	}
	export class TransferItem {
	    id: string;
	    transferId: string;
	    itemIndex: number;
	    relPath: string;
	    sourcePath?: string;
	    sizeBytes: number;
	    sha256Expected: string;
	    sha256Actual?: string;
	    chunkSize: number;
	    totalChunks: number;
	    receivedChunks: number;
	    stagingPath?: string;
	    finalPath?: string;
	    mimeType?: string;
	    textContent?: string;
	    status: string;

	    static createFrom(source: any = {}) {
	        return new TransferItem(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.transferId = source["transferId"];
	        this.itemIndex = source["itemIndex"];
	        this.relPath = source["relPath"];
	        this.sourcePath = source["sourcePath"];
	        this.sizeBytes = source["sizeBytes"];
	        this.sha256Expected = source["sha256Expected"];
	        this.sha256Actual = source["sha256Actual"];
	        this.chunkSize = source["chunkSize"];
	        this.totalChunks = source["totalChunks"];
	        this.receivedChunks = source["receivedChunks"];
	        this.stagingPath = source["stagingPath"];
	        this.finalPath = source["finalPath"];
	        this.mimeType = source["mimeType"];
	        this.textContent = source["textContent"];
	        this.status = source["status"];
	    }
	}
	export class TransferRecord {
	    id: string;
	    direction: string;
	    kind: string;
	    peerDeviceId: string;
	    peerName: string;
	    peerAddr?: string;
	    status: string;
	    conflictPolicy: string;
	    totalBytes: number;
	    transferredBytes: number;
	    totalFiles: number;
	    speedBytesPerSec: number;
	    errorMsg?: string;
	    createdAt: number;
	    updatedAt: number;
	    completedAt?: number;
	    items?: TransferItem[];

	    static createFrom(source: any = {}) {
	        return new TransferRecord(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.direction = source["direction"];
	        this.kind = source["kind"];
	        this.peerDeviceId = source["peerDeviceId"];
	        this.peerName = source["peerName"];
	        this.peerAddr = source["peerAddr"];
	        this.status = source["status"];
	        this.conflictPolicy = source["conflictPolicy"];
	        this.totalBytes = source["totalBytes"];
	        this.transferredBytes = source["transferredBytes"];
	        this.totalFiles = source["totalFiles"];
	        this.speedBytesPerSec = source["speedBytesPerSec"];
	        this.errorMsg = source["errorMsg"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.completedAt = source["completedAt"];
	        this.items = this.convertValues(source["items"], TransferItem);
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
	export class TrustedDevice {
	    deviceId: string;
	    name: string;
	    os: string;
	    publicKeyB64: string;
	    certSha256: string;
	    lastIp: string;
	    port: number;
	    favorite: boolean;
	    autoAccept: boolean;
	    allowClipboard: boolean;
	    revoked: boolean;
	    pairedAt: number;
	    lastSeenAt: number;

	    static createFrom(source: any = {}) {
	        return new TrustedDevice(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.name = source["name"];
	        this.os = source["os"];
	        this.publicKeyB64 = source["publicKeyB64"];
	        this.certSha256 = source["certSha256"];
	        this.lastIp = source["lastIp"];
	        this.port = source["port"];
	        this.favorite = source["favorite"];
	        this.autoAccept = source["autoAccept"];
	        this.allowClipboard = source["allowClipboard"];
	        this.revoked = source["revoked"];
	        this.pairedAt = source["pairedAt"];
	        this.lastSeenAt = source["lastSeenAt"];
	    }
	}

}

export namespace webshare {

	export class CreateShareInput {
	    mode: string;
	    title: string;
	    paths: string[];
	    textContent: string;
	    pin: string;
	    ttlMinutes: number;
	    maxUses: number;

	    static createFrom(source: any = {}) {
	        return new CreateShareInput(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.title = source["title"];
	        this.paths = source["paths"];
	        this.textContent = source["textContent"];
	        this.pin = source["pin"];
	        this.ttlMinutes = source["ttlMinutes"];
	        this.maxUses = source["maxUses"];
	    }
	}
	export class ShareFileItem {
	    index: number;
	    name: string;
	    sizeBytes: number;
	    sha256: string;
	    mimeType: string;

	    static createFrom(source: any = {}) {
	        return new ShareFileItem(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.name = source["name"];
	        this.sizeBytes = source["sizeBytes"];
	        this.sha256 = source["sha256"];
	        this.mimeType = source["mimeType"];
	    }
	}
	export class ShareLink {
	    id: string;
	    token: string;
	    mode: string;
	    title: string;
	    url: string;
	    allUrls: string[];
	    hasPin: boolean;
	    files: ShareFileItem[];
	    textContent?: string;
	    maxUses: number;
	    usedCount: number;
	    expiresAt: number;
	    revoked: boolean;
	    createdAt: number;

	    static createFrom(source: any = {}) {
	        return new ShareLink(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.token = source["token"];
	        this.mode = source["mode"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.allUrls = source["allUrls"];
	        this.hasPin = source["hasPin"];
	        this.files = this.convertValues(source["files"], ShareFileItem);
	        this.textContent = source["textContent"];
	        this.maxUses = source["maxUses"];
	        this.usedCount = source["usedCount"];
	        this.expiresAt = source["expiresAt"];
	        this.revoked = source["revoked"];
	        this.createdAt = source["createdAt"];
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

