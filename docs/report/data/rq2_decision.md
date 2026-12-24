| workload | phân phối | được chọn (§6.4) | I/O/op | I/O thấp nhất | I/O/op default | giảm so với default | ops/s |
|---|---|---|---|---|---|---|---|
| W1 | uniform | 90/10 split | 0.041 | redistribute before split (0.039) | 0.071 | 42.0% | 1,922,910 |
| W2 | uniform | split on overflow (bottom-up) | 2.559 | split on overflow (bottom-up) (2.559) | 2.570 | 0.4% | 270,587 |
| W3 | uniform | redistribute before split | 1.230 | redistribute before split (1.230) | 1.392 | 11.6% | 559,701 |
| W3 | zipf | redistribute before split | 0.708 | redistribute before split (0.708) | 0.817 | 13.3% | 760,902 |
| W5 | uniform | redistribute before split | 1.723 | redistribute before split (1.723) | 1.886 | 8.6% | 426,450 |
| W5 | zipf | redistribute before split | 1.057 | redistribute before split (1.057) | 1.165 | 9.3% | 602,097 |
| W7 | uniform | lazy delete | 2.493 | lazy delete (2.493) | 2.632 | 5.3% | 271,810 |
| W7 | zipf | split on overflow (bottom-up) | 2.157 | lazy delete (2.098) | 2.165 | 0.3% | 318,378 |
