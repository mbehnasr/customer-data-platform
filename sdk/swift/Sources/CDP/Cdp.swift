import Foundation

/// Cdp is the iOS ingestion client. It persists an anonymous id, batches
/// tracked events, and flushes them to the CDP gateway. See sdk/SPEC.md.
///
/// NOTE: written to the SDK spec; not yet compiled against the Swift toolchain
/// in this repo's CI (no Xcode/SPM available here).
public final class Cdp {
    private let writeKey: String
    private let endpoint: String
    private let batchSize: Int
    private let maxQueue: Int
    private let defaults = UserDefaults.standard
    private let session = URLSession.shared
    private let lock = NSLock()
    private var queue: [[String: Any]] = []
    private var timer: Timer?

    public init(
        writeKey: String,
        endpoint: String,
        batchSize: Int = 20,
        maxQueue: Int = 1000,
        flushIntervalMs: Int = 5000
    ) {
        precondition(!writeKey.isEmpty, "cdp: writeKey is required")
        self.writeKey = writeKey
        self.endpoint = endpoint.hasSuffix("/") ? String(endpoint.dropLast()) : endpoint
        self.batchSize = batchSize
        self.maxQueue = maxQueue
        if defaults.string(forKey: "cdp.anonymousId") == nil {
            defaults.set(UUID().uuidString, forKey: "cdp.anonymousId")
        }
        let interval = Double(flushIntervalMs) / 1000.0
        timer = Timer.scheduledTimer(withTimeInterval: interval, repeats: true) { [weak self] _ in
            self?.flush()
        }
    }

    private var anonymousId: String { defaults.string(forKey: "cdp.anonymousId") ?? "" }
    private var userId: String? { defaults.string(forKey: "cdp.userId") }

    /// Record a behavioral event.
    public func track(_ name: String, properties: [String: Any]? = nil) {
        guard !name.isEmpty else { return }
        var event: [String: Any] = [
            "eventId": UUID().uuidString,
            "name": name,
            "anonymousId": anonymousId,
            "occurredAt": Self.rfc3339(Date()),
        ]
        if let userId = userId { event["userId"] = userId }
        if let properties = properties { event["properties"] = properties }
        lock.lock()
        queue.append(event)
        if queue.count > maxQueue { queue.removeFirst(queue.count - maxQueue) } // drop oldest
        let shouldFlush = queue.count >= batchSize
        lock.unlock()
        if shouldFlush { flush() }
    }

    /// Link a user and set traits; persists userId for subsequent events.
    public func identify(_ userId: String, traits: [String: Any]? = nil) {
        guard !userId.isEmpty else { return }
        defaults.set(userId, forKey: "cdp.userId")
        var body: [String: Any] = ["anonymousId": anonymousId, "userId": userId]
        if let traits = traits { body["traits"] = traits }
        post("Identify", body) { _ in }
    }

    /// Clear the identified user (e.g. on logout).
    public func reset() { defaults.removeObject(forKey: "cdp.userId") }

    /// Send all queued events now.
    public func flush() {
        lock.lock()
        guard !queue.isEmpty else { lock.unlock(); return }
        let batch = Array(queue.prefix(batchSize))
        queue.removeFirst(batch.count)
        lock.unlock()
        post("Batch", ["events": batch]) { [weak self] ok in
            if !ok {
                self?.lock.lock()
                self?.queue.insert(contentsOf: batch, at: 0) // re-queue on failure
                self?.lock.unlock()
            }
        }
    }

    private func post(_ method: String, _ body: [String: Any], completion: @escaping (Bool) -> Void) {
        guard let url = URL(string: "\(endpoint)/cdp.ingest.v1.IngestService/\(method)"),
              let data = try? JSONSerialization.data(withJSONObject: body) else {
            completion(false); return
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.setValue("Bearer \(writeKey)", forHTTPHeaderField: "Authorization")
        req.httpBody = data
        session.dataTask(with: req) { _, response, error in
            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
            completion(error == nil && (200..<300).contains(code))
        }.resume()
    }

    private static func rfc3339(_ date: Date) -> String {
        let f = ISO8601DateFormatter()
        return f.string(from: date)
    }
}
