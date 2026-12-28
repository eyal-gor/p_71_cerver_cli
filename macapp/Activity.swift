// The menu bar: what your whole pool is doing right now, where each job runs,
// and how hard your computers have worked (a grid of squares, like GitHub's).
//
// Every computer's runner keeps a journal of its last 300 jobs. This Mac's is
// read directly; the others' through the gateway. The hours are added up in
// ~/.cerver/pool-load.json, because the journals themselves forget.

import AppKit
import SwiftUI

/// One job, with the computer it is on.
struct PlacedJob: Identifiable {
	let job: RelayJob
	let place: String
	let key: String  // whose color it gets: a computer's id
	var id: String { job.id }
	var ended: Double { job.at + (job.seconds ?? 0) }
}

/// Work in one hour on one computer.
struct HourLoad: Codable { var jobs = 0; var seconds = 0.0 }

struct LoadBook: Codable {
	var hours: [String: [String: HourLoad]] = [:]  // computer id → hour (hours since 1970) → work
	var seen: [String: [String]] = [:]             // computer id → job ids already counted
	var names: [String: String] = [:]

	/// Counts each finished job once. Its time is spread over the hours it ran in.
	mutating func add(_ jobs: [RelayJob], computer: String, name: String) {
		add(jobs.filter { $0.status != "running" }.map { ($0.id, $0.at, $0.seconds ?? 0) }, computer: computer, name: name)
	}
	mutating func add(_ jobs: [(id: String, at: Double, seconds: Double)], computer: String, name: String) {
		names[computer] = name
		var known = Set(seen[computer] ?? []), order = seen[computer] ?? []
		var h = hours[computer] ?? [:]
		for j in jobs where !known.contains(j.id) {
			known.insert(j.id); order.append(j.id)
			h[String(Int(j.at / 3600)), default: HourLoad()].jobs += 1
			var t = j.at
			let end = j.at + max(0, j.seconds)
			while t < end {
				let next = min(end, (floor(t / 3600) + 1) * 3600)
				h[String(Int(t / 3600)), default: HourLoad()].seconds += next - t
				t = next
			}
		}
		let oldest = Int(Date().timeIntervalSince1970 / 3600) - 24 * 200
		hours[computer] = h.filter { (Int($0.key) ?? 0) >= oldest }
		seen[computer] = Array(order.suffix(900))  // well above the 300 a computer can send again
	}

	/// All computers together, from one moment to another.
	/// `by` starts with the one that worked longest: its color is the square's.
	func work(from: Date, to: Date) -> (jobs: Int, seconds: Double, by: [(key: String, name: String, jobs: Int, seconds: Double)]) {
		let a = Int(from.timeIntervalSince1970 / 3600), b = Int((to.timeIntervalSince1970 / 3600).rounded(.up))
		var jobs = 0, seconds = 0.0, by: [(key: String, name: String, jobs: Int, seconds: Double)] = []
		for (c, h) in hours {
			var n = 0, sec = 0.0
			for i in a..<max(a, b) { if let v = h[String(i)] { n += v.jobs; sec += v.seconds } }
			if n > 0 || sec > 0 { by.append((c, names[c] ?? "A computer", n, sec)) }
			jobs += n; seconds += sec
		}
		return (jobs, seconds, by.sorted { ($0.seconds, $0.jobs, $0.key) > ($1.seconds, $1.jobs, $1.key) })
	}

	var firstHour: Date? {
		hours.values.flatMap { $0.keys }.compactMap { Int($0) }.min().map { Date(timeIntervalSince1970: Double($0) * 3600) }
	}
}

@MainActor final class PoolActivity: ObservableObject {
	static let shared = PoolActivity()
	struct Load { var cpu: Double?; var memory: Double?; var diskUsed: Double?; var diskFree: Double? }
	struct CloudComputer: Decodable, Identifiable {
		struct S: Decodable { let name: String?; let status: String? }
		let compute_id: String; let provider: String; let on: Bool; let status: String; let ran: String; let sessions: [S]?
		let started_at: String; let ran_ms: Double
		var id: String { compute_id }
		var vendor: String { ["e2b": "E2B"][provider] ?? provider.capitalized }
		var title: String { vendor + " cloud computer" }
		var key: String { "cloud:" + provider }
	}

	@Published var journals: [String: RelayJobs] = [:]
	@Published var loads: [String: Load] = [:]
	@Published var cloud: [CloudComputer] = []
	@Published var book: LoadBook
	@Published var asked = false
	var panelOpen = false

	private var places: [String: String] = [:]
	private var lastJobs = Date.distantPast, lastHistory = Date.distantPast, lastLoad = Date.distantPast, lastCloud = Date.distantPast
	private var asking = false
	private let file = NSHomeDirectory() + "/.cerver/pool-load.json"

	init() {
		book = FileManager.default.contents(atPath: file).flatMap { try? JSONDecoder().decode(LoadBook.self, from: $0) } ?? LoadBook()
	}

	var running: [PlacedJob] {
		journals.flatMap { id, j in j.running.map { PlacedJob(job: $0, place: places[id] ?? "", key: id) } }.sorted { $0.job.at < $1.job.at }
	}
	var recent: [PlacedJob] {
		journals.flatMap { id, j in j.jobs.map { PlacedJob(job: $0, place: places[id] ?? "", key: id) } }.sorted { $0.ended > $1.ended }
	}
	var cloudBusy: Int { cloud.filter { $0.on && $0.status == "busy" }.count }
	var runningCount: Int { running.count + cloudBusy }
	/// The last 24 hours, as each computer counts them.
	var dayCount: Int { journals.values.reduce(0) { $0 + $1.today.jobs } }
	var dayFailed: Int { journals.values.reduce(0) { $0 + $1.today.failed } }

	/// One color per place: this Mac, each of your computers, each cloud vendor.
	func color(_ key: String) -> NSColor {
		let vendors: [String: UInt32] = ["cloud:e2b": 0xe8864b, "cloud:vercel": 0xc477b2, "cloud:daytona": 0xf0c84c, "cloud:modal": 0x578fe4]
		if key.hasPrefix("cloud:") { return rgb(vendors[key] ?? 0xd77275, gray: false) }
		if places[key] == "This Mac" || book.names[key] == "This Mac" { return rgb(0x857cf5, gray: false) }
		let others = Set(places.keys).union(book.names.keys).filter { !$0.hasPrefix("cloud:") && places[$0] != "This Mac" && book.names[$0] != "This Mac" }.sorted()
		let own: [UInt32] = [0x35a7a7, 0x7fb556, 0xd77275, 0x578fe4]
		return rgb(own[(others.firstIndex(of: key) ?? 0) % own.count], gray: false)
	}
	/// The colors of what is running, for the icon.
	var runningColors: [NSColor] {
		running.map { color($0.key) } + cloud.filter { $0.status == "busy" }.map { color($0.key) }
	}

	/// Called every 2 seconds; asks the computers every 30, or every 4 while the panel is open.
	func tick(_ computers: [Computer], relayRunning: Bool) {
		let now = Date()
		guard !asking, now.timeIntervalSince(lastJobs) > (panelOpen ? 4 : 30) else { return }
		let pooled = computers.filter { $0.pool?.compute_id != nil }
		guard !pooled.isEmpty else { return }
		lastJobs = now
		asking = true
		let whole = now.timeIntervalSince(lastHistory) > 600
		let loadToo = panelOpen && now.timeIntervalSince(lastLoad) > 8
		let cloudToo = now.timeIntervalSince(lastCloud) > (panelOpen ? 15 : 600)
		if whole { lastHistory = now }
		if loadToo { lastLoad = now }
		if cloudToo { lastCloud = now }
		places = Dictionary(uniqueKeysWithValues: pooled.map { ($0.id, $0.isThisMac ? "This Mac" : $0.name) })
		let online = pooled.filter { $0.isThisMac ? relayRunning : ($0.pool?.online ?? false) }
		Task {
			var got: [String: RelayJobs] = [:]
			await withTaskGroup(of: (Computer, RelayJobs?, RelayStats.Compute?).self) { group in
				for c in online {
					group.addTask {
						async let j = askRunner(c, "/api/cerver/jobs", ["n": whole ? "300" : "25"], RelayJobs.self)
						async let l = loadToo ? askRunner(c, "/api/local-claude/stats", [:], RelayStats.self) : nil
						return (c, await j, await l?.compute)
					}
				}
				for await (c, j, l) in group {
					// One missed answer keeps what we knew; an offline computer drops out below.
					if let j = j { got[c.id] = j } else if let old = self.journals[c.id] { got[c.id] = old }
					if let j = j { self.book.add(j.jobs, computer: c.id, name: c.isThisMac ? "This Mac" : c.name) }
					if let l = l { self.loads[c.id] = Load(cpu: l.cpu_percent, memory: l.memory?.percent, diskUsed: l.disk?.percent, diskFree: l.disk?.free_bytes) }
				}
			}
			if cloudToo, let d = await gatewayGET("/v2/computes/activity") {
				struct A: Decodable { let computers: [CloudComputer] }
				if let a = try? JSONDecoder().decode(A.self, from: d) {
					self.cloud = a.computers.filter { $0.on }
					// A cloud computer counts once it is off, for as long as it was on.
					let f = ISO8601DateFormatter(); f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
					for c in a.computers where !c.on {
						guard let t = f.date(from: c.started_at) ?? ISO8601DateFormatter().date(from: c.started_at) else { continue }
						self.book.add([(c.id, t.timeIntervalSince1970, c.ran_ms / 1000)], computer: c.key, name: c.vendor)
					}
				}
			}
			self.journals = got
			self.asked = true
			self.asking = false
			if let d = try? JSONEncoder().encode(self.book) { try? d.write(to: URL(fileURLWithPath: self.file), options: .atomic) }
		}
	}
}

struct RunnerAnswer<T: Decodable>: Decodable { let status: Int; let body: T }

/// GET from a computer's runner: directly on this Mac, through the gateway otherwise.
func askRunner<T: Decodable>(_ c: Computer, _ path: String, _ query: [String: String], _ type: T.Type) async -> T? {
	if c.isThisMac {
		var u = URLComponents(string: "http://127.0.0.1:18081" + path)!
		if !query.isEmpty { u.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) } }
		var r = URLRequest(url: u.url!); r.timeoutInterval = 3
		guard let (d, resp) = try? await URLSession.shared.data(for: r), (resp as? HTTPURLResponse)?.statusCode == 200 else { return nil }
		return try? JSONDecoder().decode(T.self, from: d)
	}
	guard let id = c.pool?.compute_id else { return nil }
	let ask: [String: Any] = ["method": "GET", "path": path, "query": query, "timeout_ms": 8000]
	let (code, d) = await gatewayCall("POST", "/v2/computes/\(id)/exec", body: try? JSONSerialization.data(withJSONObject: ask), timeout: 12)
	guard code == 200, let d = d, let a = try? JSONDecoder().decode(RunnerAnswer<T>.self, from: d), a.status == 200 else { return nil }
	return a.body
}

// MARK: - The icon

/// The logo as an activity light: one square lit for each running job, in the
/// color of where it runs, the rest gray. Nothing running: all dim. This Mac disconnected: fainter still.
func activityLogo(lit: [NSColor], on: Bool) -> NSImage {
	// The middle lights first, so one job reads as a light and not as a corner.
	let order = [5, 6, 9, 10, 1, 2, 4, 7, 8, 11, 13, 14, 0, 3, 12, 15]
	let img = NSImage(size: NSSize(width: 16, height: 16), flipped: true) { _ in
		for i in 0..<16 {
			let n = order.firstIndex(of: i) ?? 16
			(n < lit.count ? lit[n] : NSColor(white: 0.6, alpha: on ? 0.6 : 0.28)).setFill()
			NSBezierPath(rect: NSRect(x: CGFloat(i % 4) * 4.25, y: CGFloat(i / 4) * 4.25, width: 3.25, height: 3.25)).fill()
		}
		return true
	}
	img.isTemplate = false
	return img
}

struct MenuBarIcon: View {
	@ObservedObject var m: Model
	@ObservedObject var a = PoolActivity.shared
	var body: some View {
		let n = a.runningCount
		Image(nsImage: activityLogo(lit: a.runningColors, on: m.isOn))
			.accessibilityLabel(n == 0 ? "Cerver, nothing running" : "Cerver, \(n) running")
		if n > 0 { Text("\(n)").monospacedDigit() }
	}
}

// MARK: - The panel

struct ActivityPanel: View {
	@ObservedObject var m: Model
	@ObservedObject var a = PoolActivity.shared
	@Environment(\.openWindow) private var openWindow

	var pooled: [Computer] { m.computers.filter { $0.pool?.compute_id != nil } }

	var body: some View {
		VStack(alignment: .leading, spacing: 24) {
			VStack(alignment: .leading, spacing: 0) {
				HStack(spacing: 6) {
				Text(headline).font(.system(size: 19, weight: .semibold)).tracking(-0.3).lineLimit(1).minimumScaleFactor(0.8)
				Spacer(minLength: 4)
				Button { show(nil) } label: {
					HStack(spacing: 8) {
						Image(nsImage: logoImage(size: 18))
						Text("Open Cerver").font(.system(size: 14, weight: .semibold)).lineLimit(1).fixedSize()
					}
					.padding(.horizontal, 13).frame(height: 36)
					.background(Capsule().fill(Color.primary.opacity(0.08)))
					.contentShape(Capsule())
				}
				.buttonStyle(.plain)
			}
			Text(dayLine).foregroundStyle(.secondary)
			}

			LoadGrid(book: a.book, busyNow: a.running.first?.key, color: { Color(nsColor: a.color($0)) })

			// Its squares are the key to the grid's colors.
			if !(pooled.isEmpty && a.cloud.isEmpty && pastVendors.isEmpty) { VStack(alignment: .leading, spacing: 11) {
				ForEach(pooled) { c in computer(c) }
				ForEach(a.cloud) { c in
					line(c.key, c.title, jobs: c.status == "busy" ? [(c.sessions?.first { $0.status == "running" }?.name ?? "A job", c.ran)] : []) {
						Text(c.status == "busy" ? "" : "On, not in use").foregroundStyle(.secondary)
					}
				}
				ForEach(pastVendors, id: \.key) { v in
					line(v.key, v.name, jobs: []) { Text("\(v.jobs) job\(v.jobs == 1 ? "" : "s") this week").foregroundStyle(.secondary) }
				}
			} }

			if !a.recent.isEmpty {
				VStack(alignment: .leading, spacing: 9) {
					finished(Text("Just finished"), Text("Project"), Button("All jobs") { show(.agents) }.buttonStyle(.plain))
						.font(.system(size: 12)).foregroundStyle(.secondary)
					ForEach(a.recent.prefix(3)) { r in
						finished(
							HStack(spacing: 9) {
								RoundedRectangle(cornerRadius: 2).fill(Color(nsColor: a.color(r.key))).frame(width: 9, height: 9)
								Text(r.job.jobName)
							},
							Text(r.job.projectName.isEmpty ? "–" : r.job.projectName).foregroundColor(.secondary),
							Text(r.job.status == "failed" ? "Failed" : ago(r.ended)).font(.system(size: 12).monospacedDigit())
								.foregroundColor(r.job.status == "failed" ? .red : .secondary))
						.help("\(r.job.plainTitle)\nOn \(r.place)")
					}
				}
			}

			// Everything else: disconnect, settings, update, quit.
			Menu { MenuView(m: m) } label: { Text("More").font(.system(size: 12)) }
				.menuStyle(.borderlessButton).fixedSize().foregroundStyle(.secondary)
		}
		.font(.system(size: 13))
		.padding(20)
		.frame(width: 340)
		.background(Color(nsColor: .windowBackgroundColor))  // solid: gray text must read over any window
		.onAppear { a.panelOpen = true; a.tick(m.computers, relayRunning: m.relay == .running) }
		.onDisappear { a.panelOpen = false }
	}

	var headline: String {
		if m.phase == .notSignedIn { return "Sign in to Cerver" }
		if pooled.isEmpty && m.poolChecked { return "No computers yet" }
		if !a.asked { return "One moment…" }
		let n = a.runningCount
		return n == 0 ? "All quiet" : "\(n) job\(n == 1 ? "" : "s") running"
	}
	var dayLine: String {
		if m.phase == .notSignedIn { return "Then your computers show up here" }
		if pooled.isEmpty && m.poolChecked { return "Open Cerver to add this Mac" }
		if !a.asked { return "Asking your computers" }
		return "\(a.dayCount) jobs in 24 hours" + (a.dayFailed > 0 ? ", \(a.dayFailed) failed" : "")
	}
	/// Cloud vendors that worked this week and have nothing on now.
	var pastVendors: [(key: String, name: String, jobs: Int)] {
		a.book.work(from: Date().addingTimeInterval(-7 * 86400), to: Date()).by
			.filter { v in v.key.hasPrefix("cloud:") && !a.cloud.contains { $0.key == v.key } }.map { ($0.key, $0.name, $0.jobs) }
	}

	func computer(_ c: Computer) -> some View {
		let online = c.isThisMac ? m.relay == .running : (c.pool?.online ?? false)
		let now = Date().timeIntervalSince1970
		let jobs = (a.journals[c.id]?.running ?? []).map { ($0.plainTitle, span(now - $0.at)) }
		let load = online ? a.loads[c.id] : nil
		let low = (load?.diskUsed ?? 0) >= 90  // less than a tenth of the disk left
		return line(c.id, c.isThisMac ? "This Mac" : c.name, jobs: jobs, faded: !online) {
			HStack(spacing: 0) {
				if !online { Text("Offline").foregroundStyle(.secondary) }
				if let cpu = load?.cpu { Text("CPU \(Int(cpu))%").foregroundStyle(.secondary).frame(width: 66, alignment: .trailing) }
				if let free = load?.diskFree {
					Text("\(gb(free / 1e9)) free").foregroundStyle(low ? Color.red : Color.secondary).frame(width: 86, alignment: .trailing)
						.help("Storage: \(Int(load?.diskUsed ?? 0))% full")
				}
			}
		}
	}

	/// A row of the finished jobs: the headings and the jobs share the same widths.
	func finished<A: View, B: View>(_ job: A, _ project: Text, _ when: B) -> some View {
		HStack(spacing: 10) {
			job.frame(maxWidth: .infinity, alignment: .leading)
			project.frame(width: 84, alignment: .leading)
			when.frame(width: 72, alignment: .trailing)
		}
		.lineLimit(1)
	}

	/// A colored square, a name and a fact; under it, what runs there now.
	func line<V: View>(_ key: String, _ name: String, jobs: [(String, String)], faded: Bool = false, @ViewBuilder _ fact: () -> V) -> some View {
		VStack(alignment: .leading, spacing: 4) {
			HStack(spacing: 9) {
				RoundedRectangle(cornerRadius: 2).fill(Color(nsColor: a.color(key))).frame(width: 9, height: 9).opacity(faded ? 0.35 : 1)
				Text(name).lineLimit(1)
				Spacer(minLength: 8)
				fact().font(.system(size: 12).monospacedDigit()).lineLimit(1)
			}
			ForEach(Array(jobs.prefix(4).enumerated()), id: \.offset) { _, j in
				HStack {
					Text(j.0).fontWeight(.medium).lineLimit(1)
					Spacer(minLength: 8)
					Text(j.1).font(.system(size: 12).monospacedDigit())
				}
				.foregroundStyle(Color(nsColor: a.color(key)))
				.padding(.leading, 18)
			}
		}
	}

	func show(_ p: Page?) {
		if let p = p { m.openPage = p }
		openWindow(id: "main")
		NSApp.activate(ignoringOtherApps: true)
	}
	func ago(_ t: Double) -> String {
		let s = Date().timeIntervalSince1970 - t
		return s < 60 ? "just now" : span(s) + " ago"
	}
}

func span(_ seconds: Double) -> String {
	let s = Int(max(0, seconds))
	if s < 60 { return "\(s) s" }
	if s < 3600 { return "\(s / 60) min" }
	if s < 86400 { return s % 3600 < 60 ? "\(s / 3600) h" : "\(s / 3600) h \(s % 3600 / 60) min" }
	return "\(s / 86400) d"
}

/// Squares like GitHub's: the color says where most of the work ran, its strength how much. A week by the hour, or 22 weeks by the day.
struct LoadGrid: View {
	let book: LoadBook
	let busyNow: String?  // where something runs right now
	let color: (String) -> Color
	@AppStorage("loadGridMonths") private var months = false
	@State private var pointed: (Date, Date)?

	private let left: CGFloat = 28, wide: CGFloat = 300, cal = Calendar.current

	var body: some View {
		VStack(alignment: .leading, spacing: 9) {
			HStack(spacing: 12) {
				Text(caption).foregroundStyle(pointed == nil ? .secondary : .primary).lineLimit(1)
				Spacer(minLength: 0)
				if pointed == nil {
					choice("7 days", false)
					choice("5 months", true)
				}
			}
			.font(.system(size: 12)).frame(height: 16)
			Canvas { ctx, size in
				let cols = months ? 22 : 24
				let step = (size.width - left) / CGFloat(cols), side = step - 2
				for r in 0..<7 {
					if !months || r % 2 == 1 {
						ctx.draw(Text(rowName(r)).font(.system(size: 9.5)).foregroundColor(.secondary), at: CGPoint(x: 0, y: CGFloat(r) * step + side / 2), anchor: .leading)
					}
					for c in 0..<cols {
						guard let (a, b) = when(r, c), a <= Date() else { continue }
						let w = book.work(from: a, to: b)
						let strength = level(w.seconds, w.jobs, now: busyNow != nil && b > Date())
						let hue = color(w.by.first?.key ?? busyNow ?? "")
						let box = Path(roundedRect: CGRect(x: left + CGFloat(c) * step, y: CGFloat(r) * step, width: side, height: side), cornerRadius: 2)
						ctx.fill(box, with: .color(strength == 0 ? Color.primary.opacity(0.055) : hue.opacity([0, 0.32, 0.54, 0.77, 1][strength])))
					}
				}
				for c in 0..<cols {
					if let t = columnName(c) {
						ctx.draw(Text(t).font(.system(size: 9.5)).foregroundColor(.secondary), at: CGPoint(x: left + CGFloat(c) * step, y: 7 * step + 6), anchor: .leading)
					}
				}
			}
			.frame(width: wide, height: 7 * (wide - left) / (months ? 22 : 24) + 13)
			.onContinuousHover { p in
				guard case .active(let q) = p else { pointed = nil; return }
				let step = (wide - left) / (months ? 22 : 24)
				let c = Int((q.x - left) / step), r = Int(q.y / step)
				pointed = q.x >= left && (0..<7).contains(r) && c < (months ? 22 : 24) ? when(r, c).flatMap { $0.0 <= Date() ? $0 : nil } : nil
			}
		}
	}

	func choice(_ name: String, _ value: Bool) -> some View {
		Button(name) { months = value }.buttonStyle(.plain)
			.fontWeight(months == value ? .medium : .regular)
			.foregroundStyle(months == value ? Color.primary : Color.secondary)
	}

	/// The stretch of time a square stands for.
	func when(_ r: Int, _ c: Int) -> (Date, Date)? {
		let today = cal.startOfDay(for: Date())
		if months {
			guard let week = cal.dateInterval(of: .weekOfYear, for: today)?.start,
				let a = cal.date(byAdding: .day, value: (c - 21) * 7 + r, to: week), let b = cal.date(byAdding: .day, value: 1, to: a) else { return nil }
			return (a, b)
		}
		guard let day = cal.date(byAdding: .day, value: r - 6, to: today), let a = cal.date(bySettingHour: c, minute: 0, second: 0, of: day) else { return nil }
		return (a, a.addingTimeInterval(3600))
	}
	/// Minutes of work: an hour's square is full from 30 minutes, a day's from 4 hours.
	func level(_ seconds: Double, _ jobs: Int, now: Bool) -> Int {
		if jobs == 0 && seconds == 0 { return now ? 1 : 0 }
		let m = seconds / 60 / (months ? 8 : 1)
		return m >= 30 ? 4 : m >= 10 ? 3 : m >= 2 ? 2 : 1
	}
	func rowName(_ r: Int) -> String { when(r, 0).map { $0.0.formatted(.dateTime.weekday(.abbreviated)) } ?? "" }
	func columnName(_ c: Int) -> String? {
		if !months { return c % 6 == 0 ? String(format: "%02d:00", c) : nil }
		guard let a = when(0, c)?.0, c < 20, c == 0 || cal.component(.month, from: when(0, c - 1)!.0) != cal.component(.month, from: a) else { return nil }
		if c == 0, let n = when(0, 2)?.0, cal.component(.month, from: n) != cal.component(.month, from: a) { return nil }
		return a.formatted(.dateTime.month(.abbreviated))
	}
	var caption: String {
		guard let (a, b) = pointed else {
			return months ? (book.firstHour.map { "Since \($0.formatted(.dateTime.day().month(.wide)))" } ?? "Load") : "Load"
		}
		let w = book.work(from: a, to: b)
		let day = a.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated))
		let t = months ? day : day + String(format: ", %02d:00", cal.component(.hour, from: a))
		if w.jobs == 0 && w.seconds == 0 { return t + ": no jobs" }
		return "\(t): \(w.jobs) job\(w.jobs == 1 ? "" : "s"), \(span(w.seconds)) of work"
	}
}
