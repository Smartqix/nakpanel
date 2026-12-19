import unittest

import php86_plan


class PHP86PlanTests(unittest.TestCase):
    version = '8.6.1-1+debsuryorg26.04.1+1'

    def policy(self, package):
        return (f'{package}:\n  Candidate: {self.version}\n  Version table:\n     {self.version} 501\n'
                '        -1 https://packages.sury.org/php resolute/main arm64 Packages\n')

    def test_only_named_new_packages_for_one_stable_release(self):
        plan = '\n'.join(f'Inst {name} ({self.version} resolute [arm64])' for name in sorted(php86_plan.PACKAGES))
        self.assertEqual(len(php86_plan.validate(plan, 'arm64', self.policy)), 17)
        for bad in (plan + '\nRemv php8.3-cli', plan + '\nInst zlib', plan.replace('arm64', 'amd64'),
                    plan.replace('resolute', 'other'), plan.replace('php8.6-cli', 'php8.6-cli [8.6.0]'),
                    plan.replace('php8.6-common', 'php8.6-unknown'), plan.split('\n', 1)[1]):
            with self.assertRaises(ValueError):
                php86_plan.validate(bad, 'arm64', self.policy)
        for bad in ('http://packages.sury.org/php', 'https://other.test/php'):
            with self.assertRaises(ValueError):
                php86_plan.validate(plan, 'arm64', lambda name: self.policy(name).replace('https://packages.sury.org/php', bad))
        for bad in ('8.6.1RC1', '8.6.1-beta', '8.7.1'):
            with self.assertRaises(ValueError):
                php86_plan.validate(plan.replace('8.6.1-', bad + '-'), 'arm64',
                                    lambda name: self.policy(name).replace('8.6.1-', bad + '-'))


if __name__ == '__main__':
    unittest.main()
