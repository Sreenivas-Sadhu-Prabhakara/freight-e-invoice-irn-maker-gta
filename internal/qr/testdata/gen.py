# Regenerates golden.txt with segno (pip install segno), the reference the
# encoder's tests compare against module for module. Run from this folder.
import segno
cases = []
for i, (n, lvl, mask) in enumerate([(5, 'm', 0), (20, 'l', 1), (40, 'm', 2), (120, 'm', 3), (200, 'l', 4),
                                    (300, 'm', 5), (500, 'm', 6), (700, 'l', 7), (900, 'm', 0), (1100, 'm', 3),
                                    (1500, 'l', 2), (1300, 'm', 1), (1650, 'l', 4), (2200, 'm', 5), (2900, 'l', 6)]):
    data = bytes((j * 7 + i * 13 + 32) % 95 + 32 for j in range(n))
    q = segno.make(data, error=lvl, mask=mask, mode='byte', boost_error=False, micro=False)
    rows = [''.join('1' if b else '0' for b in r) for r in q.matrix]
    cases.append('%s %d %d %d %s\n%s' % (lvl.upper(), q.version, mask, n, data.hex(), '\n'.join(rows)))
open('golden.txt', 'w').write('\n\n'.join(cases) + '\n')
