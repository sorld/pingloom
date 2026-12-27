//! Оконная статистика ICMP. Все измерения идут в миллисекундах.
//! -1 означает отсутствие ответа, -2 означает отсутствие измерения.
use std::cell::RefCell;

const CHANNELS: usize = 4;
const CAPACITY: usize = 900;
const MISSING: i32 = -2;

#[derive(Default, Debug)]
struct Stats {
    sent: usize,
    lost: usize,
    longest: usize,
    last: Option<i32>,
    median: Option<f64>,
    p95: Option<i32>,
    jitter: Option<f64>,
    maximum: Option<i32>,
}

fn measure(data: &[i32]) -> Stats {
    let mut result = Stats::default();
    let mut times = Vec::with_capacity(data.len());
    let mut run = 0;
    let (mut jitter, mut pairs) = (0_i64, 0_usize);
    let mut prev: Option<i32> = None;
    for &v in data {
        if v != MISSING {
            result.sent += 1;
        }
        if v == -1 {
            result.lost += 1;
            run += 1;
            result.longest = result.longest.max(run);
        } else {
            run = 0;
        }
        if v >= 0 {
            if let Some(p) = prev {
                jitter += (v - p).abs() as i64;
                pairs += 1;
            }
            times.push(v);
            prev = Some(v);
        } else {
            // Через разрыв соседние отсчеты не склеиваем.
            prev = None;
        }
    }
    result.last = prev;
    if pairs > 0 {
        result.jitter = Some(jitter as f64 / pairs as f64);
    }
    if !times.is_empty() {
        times.sort_unstable();
        let n = times.len();
        result.median = Some((times[(n - 1) / 2] as f64 + times[n / 2] as f64) / 2.0);
        result.p95 = Some(times[(95 * n).div_ceil(100) - 1]);
        result.maximum = Some(times[n - 1]);
    }
    result
}

#[derive(Default)]
struct Window {
    values: [Vec<i32>; CHANNELS],
    stats: [Stats; CHANNELS],
    result: u32,
}

impl Window {
    fn push(&mut self, values: [i32; CHANNELS]) {
        if self.values[0].len() >= CAPACITY {
            return;
        }
        for (i, a) in values.iter().enumerate() {
            self.values[i].push((*a).clamp(MISSING, 60000));
        }
    }

    fn evaluate(&mut self, selected: usize) {
        for i in 0..CHANNELS {
            self.stats[i] = measure(&self.values[i]);
        }
        self.result = self.diagnosis(selected);
    }

    // Отдельно проверяем совпадение пропусков в один момент, а не только проценты.
    fn diagnosis(&self, selected: usize) -> u32 {
        let n = self.values[0].len();
        let focus = &self.stats[selected];
        if n < 8 {
            return 0;
        }
        if focus.sent < 5 || self.values[selected].last() == Some(&MISSING) {
            return 1;
        }
        let (mut local, mut both) = (0, 0);
        for i in 0..n {
            if self.values[1][i] == -1 && self.values[2][i] == -1 {
                both += 1;
                if self.values[0][i] == -1 {
                    local += 1;
                }
            }
        }
        if local >= 2 && self.stats[0].median.is_some() {
            return 2;
        }
        if both >= 2 && self.stats[0].median.is_some() && self.stats[0].lost == 0 {
            return 3;
        }
        if focus.median.is_none() {
            return 4;
        }
        if focus.lost > 0 {
            return 5;
        }
        if focus.p95.unwrap_or_default() as f64 - focus.median.unwrap_or_default() > 25.0
            || focus.jitter.unwrap_or_default() > 12.0
            || focus.maximum.unwrap_or_default() as f64 - focus.median.unwrap_or_default() >= 30.0
        {
            return 6;
        }
        // Если все ответы внешнего узла ниже разрешения таймера, нельзя
        // судить о качестве пути до внешнего сервера по одной серии ICMP.
        if selected != 0 && focus.maximum == Some(0) {
            return 8;
        }
        if self.stats.iter().enumerate().any(|(i, s)| {
            i != 0
                && i != selected
                && s.sent > 0
                && (s.lost > 0
                    || s.maximum.unwrap_or_default() as f64 - s.median.unwrap_or_default() >= 30.0
                    || s.jitter.unwrap_or_default() > 12.0)
        }) {
            return 9;
        }
        7
    }
}

thread_local! {
    static WINDOW: RefCell<Window> = RefCell::new(Window::default());
}

#[no_mangle]
pub extern "C" fn reset() {
    WINDOW.with(|w| *w.borrow_mut() = Window::default());
}

#[no_mangle]
pub extern "C" fn sample(gateway: i32, control: i32, second: i32, game: i32) {
    WINDOW.with(|w| w.borrow_mut().push([gateway, control, second, game]));
}

#[no_mangle]
pub extern "C" fn evaluate(selected: u32) -> u32 {
    WINDOW.with(|w| {
        let mut window = w.borrow_mut();
        window.evaluate(selected.min(3) as usize);
        window.result
    })
}

// Значения -1 скрываются в окне. Настоящий нулевой RTT сохраняется.
#[no_mangle]
pub extern "C" fn metric(channel: u32, key: u32) -> f64 {
    WINDOW.with(|w| {
        let win = w.borrow();
        let Some(s) = win.stats.get(channel as usize) else {
            return -1.0;
        };
        match key {
            0 => s.last.map(f64::from).unwrap_or(-1.0),
            1 => s.median.unwrap_or(-1.0),
            2 => s.p95.map(f64::from).unwrap_or(-1.0),
            3 => s.jitter.unwrap_or(-1.0),
            4 if s.sent > 0 => 100.0 * s.lost as f64 / s.sent as f64,
            5 => s.lost as f64,
            6 => s.sent as f64,
            7 => s.longest as f64,
            8 => s.maximum.map(f64::from).unwrap_or(-1.0),
            _ => -1.0,
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn no_reply_is_not_zero_ping() {
        let s = measure(&[-1, -1, MISSING]);
        assert_eq!(
            (s.median, s.p95, s.jitter, s.last),
            (None, None, None, None)
        );
        assert_eq!((s.sent, s.lost, s.longest), (2, 2, 2));
    }
    #[test]
    fn jitter_stops_at_gaps() {
        let s = measure(&[10, 12, -1, 50, 54, MISSING, 0]);
        assert_eq!(s.jitter, Some(3.0));
        assert_eq!((s.median, s.p95, s.last), (Some(12.0), Some(54), Some(0)));
        assert_eq!(s.sent, 6);
    }
    #[test]
    fn percentile_and_even_median() {
        let s = measure(&(1..=100).rev().collect::<Vec<_>>());
        assert_eq!(
            (s.median, s.p95, s.maximum),
            (Some(50.5), Some(95), Some(100))
        );
    }
    #[test]
    fn simultaneous_drops() {
        for (drop, code) in [
            ([-1, -1, -1, -2], 2),
            ([2, -1, -1, -2], 3),
            ([2, -1, 35, -2], 5),
        ] {
            let mut w = Window::default();
            for _ in 0..30 {
                w.push([1, 28, 30, -2]);
            }
            for _ in 0..2 {
                w.push(drop);
            }
            w.evaluate(1);
            assert_eq!(w.result, code);
        }
    }
    #[test]
    fn silent_gateway_does_not_imply_local_loss() {
        let mut w = Window::default();
        for _ in 0..45 {
            w.push([-1, 11, 12, -2]);
        }
        w.evaluate(1);
        assert_eq!(w.result, 7);
        w.evaluate(0);
        assert_eq!(w.result, 4);
    }
    #[test]
    fn exported_window_has_fixed_limit() {
        reset();
        for i in 0..1000 {
            sample(1, i, -2, 0);
        }
        evaluate(1);
        assert_eq!(metric(1, 6), 900.0);
        assert_eq!(metric(1, 0), 899.0);
        assert_eq!(metric(2, 4), -1.0);
        assert_eq!(metric(3, 0), 0.0);
        reset();
        assert_eq!(evaluate(0), 0);
    }

    #[test]
    fn zero_tunnel_and_remote_timeout_are_not_stable() {
        let mut w = Window::default();
        for i in 0..60 {
            let google = match i {
                51 => -1,
                59 => 215,
                _ => 27,
            };
            w.push([0, 0, google, -2]);
        }
        w.evaluate(1);
        assert_eq!(w.result, 8);
        assert_eq!(w.stats[1].last, Some(0));
        assert_eq!(w.stats[2].lost, 1);
        assert_eq!(w.stats[2].last, Some(215));
        w.evaluate(2);
        assert_eq!(w.result, 5);
        w.evaluate(0);
        assert_eq!(w.result, 9);
    }

    #[test]
    fn missing_latest_probe_is_not_a_healthy_path() {
        let mut w = Window::default();
        for _ in 0..59 {
            w.push([1, 20, 19, -2]);
        }
        w.push([1, 20, 215, -2]);
        w.evaluate(2);
        assert_eq!(w.result, 6);
        w.evaluate(1);
        assert_eq!(w.result, 9);
        w.push([1, -2, 19, -2]);
        w.evaluate(1);
        assert_eq!(w.result, 1);
    }
}
