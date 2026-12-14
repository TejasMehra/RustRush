use std::io::{BufReader, Read, Write};
use std::net::{Shutdown, TcpListener, TcpStream};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

static CONNECTIONS: AtomicUsize = AtomicUsize::new(0);

struct ConnectionGuard;
impl Drop for ConnectionGuard {
    fn drop(&mut self) {
        CONNECTIONS.fetch_sub(1, Ordering::SeqCst);
    }
}

// A schema-specific JSON reader: only an object containing these two fields is supported.
struct Parser<'a> {
    body: &'a [u8],
    pos: usize,
}

impl Parser<'_> {
    fn whitespace(&mut self) {
        while matches!(self.body.get(self.pos), Some(b' ' | b'\t' | b'\r' | b'\n')) {
            self.pos += 1;
        }
    }

    fn consume(&mut self, byte: u8) -> bool {
        self.whitespace();
        if self.body.get(self.pos) == Some(&byte) {
            self.pos += 1;
            true
        } else {
            false
        }
    }

    fn key(&mut self) -> Option<String> {
        if !self.consume(b'"') {
            return None;
        }
        let mut key = String::new();
        loop {
            let byte = *self.body.get(self.pos)?;
            self.pos += 1;
            match byte {
                b'"' => return Some(key),
                b'\\' => {
                    let escaped = *self.body.get(self.pos)?;
                    self.pos += 1;
                    let ch = match escaped {
                        b'"' | b'\\' | b'/' => escaped,
                        b'b' => 8,
                        b'f' => 12,
                        b'n' => b'\n',
                        b'r' => b'\r',
                        b't' => b'\t',
                        b'u' => {
                            let hex = self.body.get(self.pos..self.pos + 4)?;
                            self.pos += 4;
                            if !hex.iter().all(u8::is_ascii_hexdigit) {
                                return None;
                            }
                            let text = std::str::from_utf8(hex).ok()?;
                            let code = u16::from_str_radix(text, 16).ok()?;
                            u8::try_from(code).ok()?
                        }
                        _ => return None,
                    };
                    key.push(char::from(ch));
                }
                0x20..=0x7f => key.push(char::from(byte)),
                _ => return None,
            }
        }
    }

    fn integer(&mut self) -> Option<i64> {
        self.whitespace();
        let negative = self.body.get(self.pos) == Some(&b'-');
        if negative {
            self.pos += 1;
        }
        let start = self.pos;
        while self.body.get(self.pos).is_some_and(u8::is_ascii_digit) {
            self.pos += 1;
        }
        let digits = &self.body[start..self.pos];
        if digits.is_empty() || (digits.len() > 1 && digits[0] == b'0') || digits.len() > 7 {
            return None;
        }
        let value: i64 = std::str::from_utf8(digits).ok()?.parse().ok()?;
        if value > 1_000_000 {
            return None;
        }
        Some(if negative { -value } else { value })
    }

    fn values(&mut self) -> Option<Vec<i64>> {
        if !self.consume(b'[') {
            return None;
        }
        let mut values = Vec::new();
        loop {
            values.push(self.integer()?);
            if values.len() > 100 {
                return None;
            }
            if self.consume(b']') {
                return Some(values);
            }
            if !self.consume(b',') {
                return None;
            }
        }
    }
}

fn aggregate(body: &[u8]) -> Option<String> {
    let mut parser = Parser { body, pos: 0 };
    if !parser.consume(b'{') {
        return None;
    }
    let mut values = None;
    let mut minimum = None;
    loop {
        let key = parser.key()?;
        if !parser.consume(b':') {
            return None;
        }
        match key.as_str() {
            "values" if values.is_none() => values = Some(parser.values()?),
            "minimum" if minimum.is_none() => minimum = Some(parser.integer()?),
            _ => return None,
        }
        if parser.consume(b'}') {
            break;
        }
        if !parser.consume(b',') {
            return None;
        }
    }
    parser.whitespace();
    if parser.pos != body.len() {
        return None;
    }
    let minimum = minimum?;
    let selected: Vec<i64> = values?.into_iter().filter(|v| *v >= minimum).collect();
    if selected.is_empty() {
        return Some("{\"count\":0,\"sum\":0,\"min\":null,\"max\":null}".to_owned());
    }
    Some(format!(
        "{{\"count\":{},\"sum\":{},\"min\":{},\"max\":{}}}",
        selected.len(),
        selected.iter().sum::<i64>(),
        selected.iter().min()?,
        selected.iter().max()?
    ))
}

fn read_line(reader: &mut BufReader<TcpStream>, remaining: &mut usize) -> Option<Vec<u8>> {
    let mut line = Vec::new();
    loop {
        if *remaining == 0 {
            return None;
        }
        let mut byte = [0];
        reader.read_exact(&mut byte).ok()?;
        *remaining -= 1;
        line.push(byte[0]);
        if line.ends_with(b"\r\n") {
            line.truncate(line.len() - 2);
            return Some(line);
        }
    }
}

fn reply(
    stream: &mut TcpStream,
    status: &str,
    body: &str,
    close: bool,
    head: bool,
) -> std::io::Result<()> {
    let response = format!("HTTP/1.1 {status}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: {}\r\n\r\n{}",
        body.len(), if close { "close" } else { "keep-alive" }, if head { "" } else { body });
    stream.write_all(response.as_bytes())?;
    stream.flush()
}

fn close_after_response(stream: &TcpStream, reader: &mut BufReader<TcpStream>) {
    let _ = stream.shutdown(Shutdown::Write);
    let _ = stream.set_read_timeout(Some(Duration::from_secs(1)));
    let mut buffer = [0; 1024];
    let mut remaining = 8192;
    while remaining > 0 {
        let size = remaining.min(buffer.len());
        match reader.read(&mut buffer[..size]) {
            Ok(0) | Err(_) => break,
            Ok(count) => remaining -= count,
        }
    }
}

fn serve(mut stream: TcpStream) {
    let _guard = ConnectionGuard;
    if stream.set_nodelay(true).is_err() {
        return;
    }
    let _ = stream.set_read_timeout(Some(Duration::from_secs(10)));
    let _ = stream.set_write_timeout(Some(Duration::from_secs(10)));
    let Ok(copy) = stream.try_clone() else { return };
    let mut reader = BufReader::new(copy);
    for request_no in 0..100 {
        let mut remaining = 8192;
        let Some(line) = read_line(&mut reader, &mut remaining) else {
            return;
        };
        let Ok(line) = std::str::from_utf8(&line) else {
            return;
        };
        let parts: Vec<_> = line.split(' ').collect();
        if parts.len() != 3 || parts[2] != "HTTP/1.1" {
            return;
        }
        let mut length: Option<usize> = None;
        let mut invalid_length = false;
        let mut transfer_encoding = false;
        let mut close = request_no == 99;
        loop {
            let Some(line) = read_line(&mut reader, &mut remaining) else {
                return;
            };
            if line.is_empty() {
                break;
            }
            let Ok(line) = std::str::from_utf8(&line) else {
                return;
            };
            let Some((name, value)) = line.split_once(':') else {
                return;
            };
            let value = value.trim();
            if name.eq_ignore_ascii_case("content-length") {
                if length.is_some()
                    || value.is_empty()
                    || !value.bytes().all(|b| b.is_ascii_digit())
                {
                    invalid_length = true;
                } else {
                    length = Some(value.parse().unwrap_or(usize::MAX));
                }
            } else if name.eq_ignore_ascii_case("transfer-encoding") {
                transfer_encoding = true;
            } else if name.eq_ignore_ascii_case("connection")
                && value
                    .split(',')
                    .any(|v| v.trim().eq_ignore_ascii_case("close"))
            {
                close = true;
            }
        }
        if parts[0] == "POST" && parts[1] == "/aggregate" {
            if transfer_encoding || invalid_length || length.is_none() {
                let _ = reply(
                    &mut stream,
                    "411 Length Required",
                    "{\"error\":\"content length required\"}",
                    true,
                    false,
                );
                close_after_response(&stream, &mut reader);
                return;
            }
            let size = length.unwrap();
            if size > 1024 {
                let _ = reply(
                    &mut stream,
                    "413 Payload Too Large",
                    "{\"error\":\"body too large\"}",
                    true,
                    false,
                );
                close_after_response(&stream, &mut reader);
                return;
            }
            let mut body = vec![0; size];
            if reader.read_exact(&mut body).is_err() {
                return;
            }
            let (status, body) = match aggregate(&body) {
                Some(body) => ("200 OK", body),
                None => (
                    "400 Bad Request",
                    "{\"error\":\"invalid input\"}".to_owned(),
                ),
            };
            if reply(&mut stream, status, &body, close, false).is_err() || close {
                return;
            }
        } else {
            // Do not interpret an unread request body as the next request.
            close |= transfer_encoding || invalid_length || length.unwrap_or(0) != 0;
            let (status, body) = if parts[0] == "GET" && parts[1] == "/ready" {
                ("200 OK", "{\"ready\":true}")
            } else {
                ("404 Not Found", "{\"error\":\"not found\"}")
            };
            if reply(&mut stream, status, body, close, parts[0] == "HEAD").is_err() {
                return;
            }
            if close {
                close_after_response(&stream, &mut reader);
                return;
            }
        }
    }
}

fn main() -> std::io::Result<()> {
    let listener = TcpListener::bind("0.0.0.0:8080")?;
    for incoming in listener.incoming() {
        let Ok(stream) = incoming else { continue };
        if CONNECTIONS.fetch_add(1, Ordering::SeqCst) >= 128 {
            CONNECTIONS.fetch_sub(1, Ordering::SeqCst);
            continue;
        }
        if std::thread::Builder::new()
            .spawn(move || serve(stream))
            .is_err()
        {
            CONNECTIONS.fetch_sub(1, Ordering::SeqCst);
        }
    }
    Ok(())
}
