import CoreLocation

/// The robot's map of campus: a set of nodes it can travel between.
///
/// Only key nodes (places where food is picked up or dropped off) are shown to
/// users. Right now the only key nodes are buildings with food. Plain waypoints
/// and the edges between nodes come later with the robot's real path graph.
///
/// Coordinates are building centres from OpenStreetMap (Oct 2026).

enum KeyNodeKind: String, Sendable {
    case food
    case dropoff
}

struct KeyNode: Hashable, Sendable {
    var name: String
    /// Short label for the map.
    var label: String
    var kind: KeyNodeKind
    var area: String
    /// What's to eat inside. Searchable.
    var venues: [String]
    /// Extra search terms: nicknames, stations, what they sell.
    var aliases: [String]
}

struct CampusNode: Hashable, Sendable {
    var id: String
    var lng: Double
    var lat: Double
    /// Present only on nodes users can pick.
    var key: KeyNode?
}

/// A node users can pick.
struct KeyNodeEntry: Identifiable, Hashable, Sendable {
    var id: String
    var lng: Double
    var lat: Double
    var key: KeyNode

    var lngLat: LngLat { LngLat(lng, lat) }
    var coordinate: CLLocationCoordinate2D { lngLat.coordinate }
}

private let nodes: [CampusNode] = [
    CampusNode(id: "duc", lng: -90.31048, lat: 38.64778, key: KeyNode(
        name: "Danforth University Center", label: "DUC", kind: .food, area: "Main campus",
        venues: ["DUC dining hall", "Café Bergson", "Ibby's"],
        aliases: ["duc", "bergson", "ibbys", "tacos", "pizza"])),
    CampusNode(id: "bears-den", lng: -90.313, lat: 38.64478, key: KeyNode(
        name: "Bear's Den", label: "Bear's Den", kind: .food, area: "South 40",
        venues: ["Bear's Den", "Cherry Tree Café", "Paws & Go"],
        aliases: ["bd", "south 40", "grizzly grill", "ciao down", "comfort", "l'chaim", "sizzle & stir", "wurld fusion"])),
    CampusNode(id: "olin-library", lng: -90.30773, lat: 38.64858, key: KeyNode(
        name: "Olin Library", label: "Olin Library", kind: .food, area: "Main campus",
        venues: ["Whispers Café"],
        aliases: ["whispers", "kaldi's", "corner 17", "library", "coffee"])),
    CampusNode(id: "schnuck-pavilion", lng: -90.30384, lat: 38.64838, key: KeyNode(
        name: "Schnuck Pavilion", label: "Schnuck Pavilion", kind: .food, area: "East End",
        venues: ["Parkside Café"],
        aliases: ["parkside", "beast craft", "bbq", "lajoy's", "east end"])),
    CampusNode(id: "lopata-hall", lng: -90.30619, lat: 38.64912, key: KeyNode(
        name: "Lopata Hall", label: "Lopata", kind: .food, area: "Engineering",
        venues: ["Stanley's"],
        aliases: ["stanleys", "fuji san", "sushi", "poke", "engineering"])),
    CampusNode(id: "hillman-hall", lng: -90.30477, lat: 38.64685, key: KeyNode(
        name: "Hillman Hall", label: "Hillman", kind: .food, area: "East End",
        venues: ["Grounds for Change"],
        aliases: ["coffeestamp", "empanadas", "brown school", "coffee"])),
    CampusNode(id: "anheuser-busch-hall", lng: -90.31207, lat: 38.64972, key: KeyNode(
        name: "Anheuser-Busch Hall", label: "Law School", kind: .food, area: "West campus",
        venues: ["Law Café"],
        aliases: ["law", "collins farms", "salad", "smoothies"])),
    CampusNode(id: "bauer-hall", lng: -90.31064, lat: 38.64951, key: KeyNode(
        name: "Bauer Hall", label: "Bauer", kind: .food, area: "Olin Business School",
        venues: ["Coma Coffee"],
        aliases: ["olin business", "business school", "knight", "coffee"])),
    // The three below come from the 2020 campus map. Check that they still serve food.
    CampusNode(id: "mallinckrodt", lng: -90.30952, lat: 38.64748, key: KeyNode(
        name: "Mallinckrodt Student Center", label: "Mallinckrodt", kind: .food, area: "Main campus",
        venues: ["Subway"],
        aliases: ["mallinckrodt", "subs", "sandwiches"])),
    CampusNode(id: "simon-hall", lng: -90.31154, lat: 38.64814, key: KeyNode(
        name: "Simon Hall", label: "Simon", kind: .food, area: "Olin Business School",
        venues: ["Einstein Bros. Bagels"],
        aliases: ["einstein", "bagels", "breakfast"])),
    CampusNode(id: "village-house", lng: -90.31402, lat: 38.65059, key: KeyNode(
        name: "Village House", label: "Village", kind: .food, area: "The Village",
        venues: ["Village café"],
        aliases: ["village", "north side"])),
]

/// West, south, east, north: the Danforth campus plus the South 40, with some slack.
struct Bounds: Sendable {
    var west: Double
    var south: Double
    var east: Double
    var north: Double

    var center: LngLat { LngLat((west + east) / 2, (south + north) / 2) }
}

let campusBounds = Bounds(west: -90.3225, south: 38.6395, east: -90.2955, north: 38.6555)

/// Panning stops a little past campus so the map never drifts off to the suburbs.
let panLimit = Bounds(west: -90.335, south: 38.632, east: -90.283, north: 38.663)

/// Key nodes, A→Z. Async so a backend lookup can replace it without touching the UI.
func getKeyNodes() async -> [KeyNodeEntry] {
    nodes
        .compactMap { n in n.key.map { KeyNodeEntry(id: n.id, lng: n.lng, lat: n.lat, key: $0) } }
        .sorted { $0.key.name.localizedStandardCompare($1.key.name) == .orderedAscending }
}
