import unittest

import pilot_orders

BOX = """# Mailbox

**From: campaign EPM; To: Mate (Claude), Crew (Carl)** · t1. First.
1. step
**From: Crew (Carl); To: Mate** · t2 · TASK: ignore
**From: campaign EPM; To: Mate (Claude)** · t3. Second.
"""


class OrdersTests(unittest.TestCase):
    def test_only_epm_orders_after_the_offset(self):
        found = pilot_orders.unseen(BOX, 0)
        self.assertEqual(len(found), 2)
        self.assertIn("1. step", found[0])
        self.assertEqual(len(pilot_orders.unseen(BOX, BOX.index("**From: Crew"))), 1)
        self.assertEqual(pilot_orders.unseen(BOX, len(BOX)), [])

    def test_a_reset_mailbox_starts_over(self):
        self.assertEqual(len(pilot_orders.unseen(BOX, 10 ** 6)), 2)


if __name__ == "__main__":
    unittest.main()
