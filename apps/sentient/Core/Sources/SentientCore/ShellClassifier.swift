import Foundation

/// Reads a shell command the agent typed and says, best-effort, what it does in plain terms.
/// It sees only the typed text: what a script does inside is invisible to it.
public enum ShellClassifier {
    public struct Piece: Equatable {
        public var kind: ActionKind
        public var subject: String?
        public init(_ kind: ActionKind, _ subject: String? = nil) {
            self.kind = kind
            self.subject = subject
        }
    }

    /// The plain actions in a command; empty means "nothing we recognize" (the caller shows "ran a command").
    public static func classify(_ command: String) -> [Piece] {
        var pieces: [Piece] = []
        for segment in segments(command) {
            pieces.append(contentsOf: classify(segment: segment))
        }
        return pieces
    }

    /// For an `mv` with one source and one destination, the source as typed (the classifier keeps only the destination).
    public static func moveSource(_ command: String) -> String? {
        for segment in segments(command) {
            var tokens = segment
            while let first = tokens.first, isAssignment(first) || prefixes.contains(first) { tokens.removeFirst() }
            let cleaned = withoutRedirects(tokens)
            guard cleaned.first == "mv" else { continue }
            let plain = cleaned.dropFirst().filter { !$0.hasPrefix("-") }
            return plain.count == 2 ? plain[0] : nil
        }
        return nil
    }

    // MARK: - rules

    // Read a file when one is named (with no path they read the pipe, which is not a file read).
    private static let readers: Set<String> = [
        "cat", "head", "tail", "less", "more", "grep", "egrep", "rg", "wc", "stat", "file", "diff", "bat",
    ]
    // Look at a folder even with no path (the current one).
    private static let listers: Set<String> = ["find", "ls", "tree", "du", "df"]
    private static let prefixes: Set<String> = ["sudo", "time", "nohup", "command", "exec", "xargs", "env", "nice"]

    private static func classify(segment raw: [String]) -> [Piece] {
        var tokens = raw
        // Drop leading VAR=value assignments and wrappers like sudo / xargs.
        while let first = tokens.first, isAssignment(first) || prefixes.contains(first) { tokens.removeFirst() }
        let cleaned = withoutRedirects(tokens)
        guard let word = cleaned.first else { return [] }
        let args = Array(cleaned.dropFirst())
        let plain = args.filter { !$0.hasPrefix("-") }
        var pieces: [Piece] = redirects(in: tokens)

        switch word {
        case "rm", "rmdir", "unlink", "shred", "trash":
            pieces += plain.map { Piece(.removed, $0) }
        case "mv":
            if let last = plain.last { pieces.append(Piece(.moved, last)) }
        case "cp":
            if let last = plain.last { pieces.append(Piece(.created, last)) }
        case "mkdir", "touch":
            pieces += plain.map { Piece(.created, $0) }
        case "sed", "perl":
            if args.contains(where: { $0 == "-i" || $0.hasPrefix("-i") || $0.hasPrefix("-pi") }), let last = plain.last {
                pieces.append(Piece(.updated, last))
            } else if word == "sed" { pieces += readPiece(plain.dropFirst()) }
        case "git":
            pieces += git(args)
        case "curl", "wget":
            if let url = args.first(where: { $0.hasPrefix("http://") || $0.hasPrefix("https://") }) {
                if !isLocal(url) { pieces.append(Piece(.network, url)) }
            } else if let host = plain.first, !isLocal(host) {
                pieces.append(Piece(.network, host))
            }
        case "ssh", "scp", "rsync", "sftp", "ftp", "nc":
            pieces.append(Piece(.network, plain.first))
        case "open":
            if let i = args.firstIndex(of: "-a"), i + 1 < args.count {
                pieces.append(Piece(.appCalled, args[i + 1]))
            } else if let target = plain.first {
                pieces.append(Piece(.appCalled, target))
            }
        case "osascript":
            if let app = appName(inScript: raw.joined(separator: " ")) { pieces.append(Piece(.appCalled, app)) }
        default:
            if listers.contains(word) {
                pieces.append(Piece(.read, plain.first))
            } else if readers.contains(word) {
                pieces += readPiece(word == "grep" || word == "egrep" || word == "rg" ? plain.dropFirst() : plain[...])
            }
        }
        return pieces
    }

    // A read is only counted when a path is named.
    private static func readPiece(_ paths: ArraySlice<String>) -> [Piece] {
        paths.prefix(1).map { Piece(.read, $0) }
    }

    // Drops redirections (> file, >> file, 2>&1, < file) so they are not mistaken for arguments.
    private static func withoutRedirects(_ tokens: [String]) -> [String] {
        var out: [String] = []
        var skipNext = false
        for t in tokens {
            if skipNext { skipNext = false; continue }
            if [">", ">>", "1>", "1>>", "2>", "2>>", "<"].contains(t) { skipNext = true; continue }
            if t.hasPrefix(">") || t.hasPrefix("2>") || t.hasPrefix("1>") || t.hasPrefix("<") { continue }
            out.append(t)
        }
        return out
    }

    private static func git(_ args: [String]) -> [Piece] {
        var rest = args[...]
        while let a = rest.first, a.hasPrefix("-") {
            rest.removeFirst()
            if a == "-C" || a == "-c", !rest.isEmpty { rest.removeFirst() }
        }
        guard let sub = rest.first else { return [] }
        let tail = rest.dropFirst().filter { !$0.hasPrefix("-") }
        switch sub {
        case "rm": return tail.map { Piece(.removed, $0) }
        case "push", "pull", "fetch", "clone": return [Piece(.network, "git " + sub)]
        default: return [Piece(.sourceControl, "git " + sub)]
        }
    }

    private static let navigation: Set<String> = ["cd", "pushd", "popd"]

    /// True when the command only moves around folders (cd and friends): nothing worth showing.
    public static func isOnlyNavigation(_ command: String) -> Bool {
        let segs = segments(command)
        return !segs.isEmpty && segs.allSatisfy { seg in
            seg.first.map { navigation.contains($0) } ?? false
        }
    }

    // `> file` and `>> file` write a file (we cannot tell create from update).
    private static func redirects(in tokens: [String]) -> [Piece] {
        var out: [Piece] = []
        for (i, t) in tokens.enumerated() {
            if t == ">" || t == ">>" || t == "1>" || t == "1>>", i + 1 < tokens.count, tokens[i + 1] != "/dev/null" {
                out.append(Piece(.updated, tokens[i + 1]))
            } else if t.hasPrefix(">") && t.count > 1 && !t.hasPrefix(">&") && t != ">/dev/null" && t != ">>/dev/null" {
                out.append(Piece(.updated, String(t.drop(while: { $0 == ">" }))))
            }
        }
        return out
    }

    private static func isAssignment(_ t: String) -> Bool {
        guard let eq = t.firstIndex(of: "="), eq != t.startIndex else { return false }
        return t[t.startIndex..<eq].allSatisfy { $0.isLetter || $0.isNumber || $0 == "_" }
    }

    private static func isLocal(_ url: String) -> Bool {
        let u = url.lowercased()
        return u.contains("://127.") || u.contains("://localhost") || u.contains("://[::1]") || u.hasPrefix("127.") || u.hasPrefix("localhost")
    }

    // tell application "Mail" ...
    private static func appName(inScript s: String) -> String? {
        guard let r = s.range(of: #"tell application \\?"([^"\\]+)"#, options: .regularExpression) else { return nil }
        let m = String(s[r])
        return m.split(separator: "\"").last.map(String.init)
    }

    // MARK: - tokenizer

    /// Splits a command into segments (at && || ; | & and newlines, outside quotes) of tokens,
    /// dropping heredoc bodies so their text is never mistaken for commands.
    static func segments(_ command: String) -> [[String]] {
        var segs: [[String]] = []
        var tokens: [String] = []
        var cur = ""
        var hasCur = false
        var quote: Character? = nil
        let chars = Array(command)
        var i = 0

        func endToken() { if hasCur { tokens.append(cur); cur = ""; hasCur = false } }
        func endSegment() { endToken(); if !tokens.isEmpty { segs.append(tokens); tokens = [] } }

        while i < chars.count {
            let c = chars[i]
            if let q = quote {
                if c == q { quote = nil }
                else if c == "\\" && q == "\"" && i + 1 < chars.count { cur.append(chars[i + 1]); i += 1 }
                else { cur.append(c) }
                i += 1
                continue
            }
            switch c {
            case "'", "\"":
                quote = c
                hasCur = true
            case "\\":
                if i + 1 < chars.count { cur.append(chars[i + 1]); hasCur = true; i += 1 }
            case " ", "\t":
                endToken()
            case "\n", ";":
                endSegment()
            case "|", "&":
                // && and || and a single | or &
                if i + 1 < chars.count, chars[i + 1] == c { i += 1 }
                if c == "&", cur.hasSuffix(">") || (i > 0 && (chars[i - 1] == ">" || chars[i - 1] == "<")) {
                    cur.append(c); hasCur = true   // 2>&1 and >&2 are redirections, not separators
                } else {
                    endSegment()
                }
            case "<":
                if i + 1 < chars.count, chars[i + 1] == "<", !(i + 2 < chars.count && chars[i + 2] == "<") {
                    // heredoc: <<EOF, <<-EOF, <<'EOF': skip to the line that is just the delimiter
                    var j = i + 2
                    if j < chars.count, chars[j] == "-" { j += 1 }
                    var delim = ""
                    while j < chars.count, !chars[j].isWhitespace {
                        if chars[j] != "'" && chars[j] != "\"" && chars[j] != "\\" { delim.append(chars[j]) }
                        j += 1
                    }
                    // the body starts on the next line
                    var k = j
                    while k < chars.count, chars[k] != "\n" { k += 1 }
                    // finish the rest of this line normally, then drop the body
                    let rest = String(chars[j..<min(k, chars.count)])
                    let after = bodyEnd(chars, from: k + 1, delim: delim)
                    endToken()
                    // Continue with what is left of the first line, then whatever follows the body.
                    let tail = after < chars.count ? String(chars[after...]) : ""
                    if rest.trimmingCharacters(in: .whitespaces).isEmpty {
                        if !tokens.isEmpty { segs.append(tokens) }
                        return segs + segments(tail)
                    }
                    return segs + segments(rest + "\n" + tail, carry: tokens)
                }
                cur.append(c); hasCur = true
            default:
                cur.append(c)
                hasCur = true
            }
            i += 1
        }
        endSegment()
        return segs
    }

    private static func segments(_ command: String, carry: [String]) -> [[String]] {
        var inner = segments(command)
        if !carry.isEmpty {
            if inner.isEmpty { inner = [carry] } else { inner[0] = carry + inner[0] }
        }
        return inner
    }

    // Index just after the line holding only the heredoc delimiter (or the end).
    private static func bodyEnd(_ chars: [Character], from start: Int, delim: String) -> Int {
        var lineStart = start
        while lineStart < chars.count {
            var end = lineStart
            while end < chars.count, chars[end] != "\n" { end += 1 }
            let line = String(chars[lineStart..<end]).trimmingCharacters(in: .whitespaces)
            if line == delim { return min(end + 1, chars.count) }
            lineStart = end + 1
        }
        return chars.count
    }
}
