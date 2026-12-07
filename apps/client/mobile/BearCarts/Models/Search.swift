import Foundation

/// Lowercase, no accents or apostrophes, so "ibbys" finds "Ibby's" and "cafe" finds "Café".
private func norm(_ s: String) -> String {
    s.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: nil)
        .lowercased()
        .replacingOccurrences(of: "'", with: "")
        .replacingOccurrences(of: "\u{2019}", with: "")
}

/// 3 = starts with the query, 2 = a word starts with it, 1 = contains it.
private func matchStrength(_ text: String, _ q: String) -> Int {
    let t = norm(text)
    if t.hasPrefix(q) { return 3 }
    if t.contains(" \(q)") { return 2 }
    return t.contains(q) ? 1 : 0
}

private func score(_ node: KeyNodeEntry, _ q: String) -> Int {
    let k = node.key
    let fields: [([String], Int)] = [
        ([k.name, k.label], 3),
        (k.venues, 2),
        (k.aliases + [k.area], 1),
    ]
    var best = 0
    for (texts, weight) in fields {
        for text in texts { best = max(best, matchStrength(text, q) * weight) }
    }
    return best
}

/// Key nodes matching the query, best first. An empty query returns every node, in the order given (A→Z).
func searchKeyNodes(_ nodes: [KeyNodeEntry], _ query: String) -> [KeyNodeEntry] {
    let q = norm(query.trimmingCharacters(in: .whitespacesAndNewlines))
    guard !q.isEmpty else { return nodes }
    let scored: [(node: KeyNodeEntry, s: Int)] = nodes.map { ($0, score($0, q)) }.filter { $0.s > 0 }
    let ranked = scored.sorted { a, b in
        if a.s != b.s { return a.s > b.s }
        return a.node.key.name.localizedStandardCompare(b.node.key.name) == .orderedAscending
    }
    return ranked.map(\.node)
}
